"""One-time deployment to a supported Linux speaker, using a trusted SSH host key."""
import argparse
from datetime import datetime, timedelta, timezone
from getpass import getpass
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import secrets
import subprocess

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization as ser
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID

BASE = Path(__file__).resolve().parent
ROOT = "/data/opt/alice-panel"
INIT = "/etc/init.d/S99zzz-orbit"


def certificate(host):
    key = ec.generate_private_key(ec.SECP256R1())
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "Orbita")])
    now = datetime.now(timezone.utc)
    cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name)
            .public_key(key.public_key()).serial_number(x509.random_serial_number())
            .not_valid_before(now - timedelta(minutes=5)).not_valid_after(now + timedelta(days=365))
            .add_extension(x509.SubjectAlternativeName([x509.IPAddress(host)]), False)
            .add_extension(x509.BasicConstraints(ca=False, path_length=None), True)
            .sign(key, hashes.SHA256()))
    return cert, key.private_bytes(ser.Encoding.PEM, ser.PrivateFormat.PKCS8, ser.NoEncryption())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("host", type=ipaddress.IPv4Address)
    parser.add_argument("--port", type=int, default=2222)
    parser.add_argument("--identity", type=Path, required=True)
    parser.add_argument("--known-hosts", type=Path)
    parser.add_argument("--settings", type=Path, default=BASE / "settings.example.json")
    parser.add_argument("--apply", action="store_true", help="install after preflight")
    args = parser.parse_args()
    if not args.host.is_private or args.host.is_loopback or args.host.is_unspecified:
        parser.error("Use a private LAN address")
    cfg = json.loads(args.settings.read_text(encoding="utf-8-sig"))
    if not cfg.get("name"):
        parser.error("Set the station name")
    ssh = ["ssh", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o",
           "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=6", "-p", str(args.port),
           "-i", str(args.identity)]
    if args.known_hosts:
        ssh.extend(["-o", "UserKnownHostsFile="+args.known_hosts.as_posix()])
    ssh.append("root@" + str(args.host))

    def remote(command, payload=b""):
        return subprocess.run(ssh+[command], input=payload, stdout=subprocess.PIPE,
                              check=True, timeout=90).stdout

    info = remote("set -eu; test ! -e "+ROOT+"; test ! -e "+INIT+
                  "; test -x /data/opt/alisa-standalone/bin/alisa-standalone; "
                  "test -d /etc/init.d; test -w /data/opt; command -v sha256sum >/dev/null; "
                  "uname -m; df -k /data | tail -1").decode().splitlines()
    if info[0] not in ("aarch64", "arm64", "armv7l") or int(info[-1].split()[-3]) < 12288:
        parser.error("Check CPU architecture and /data space (12 MiB minimum)")
    print("Preflight OK:", info[0])
    if not args.apply:
        return
    env = dict(os.environ, GOOS="linux", GOARCH="arm" if info[0]=="armv7l" else "arm64",
               GOARM="7", CGO_ENABLED="0")
    subprocess.run(["go","build","-trimpath","-ldflags=-s -w","-o","panel","."],
                   cwd=BASE,env=env,check=True)
    pin = getpass("Choose 10 random digits for Orbita: ")
    if len(pin)!=10 or not pin.isascii() or not pin.isdigit() or pin!=getpass("Repeat: "):
        parser.error("Expected matching 10-digit codes")
    cert, key = certificate(args.host)
    token = secrets.token_hex(32)
    folder = Path.home()/".orbita"/str(args.host)
    folder.mkdir(mode=0o700,parents=True,exist_ok=False)
    pairing = folder/"pairing.json"
    with os.fdopen(os.open(pairing, os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o600),"w") as out:
        json.dump({"url":f"https://{args.host}:9443","fingerprint":cert.fingerprint(hashes.SHA256()).hex(),
                   "token":token},out,indent=2)
    remote("umask 077; mkdir "+ROOT)
    files = {"cert.pem":cert.public_bytes(ser.Encoding.PEM),"key.pem":key,
             "ha-api.key":token.encode(),"session":secrets.token_hex(32).encode(),
             "pin":pin.encode(),"settings.json":json.dumps(cfg).encode(),
             "panel":(BASE/"panel").read_bytes(),
             "init":(BASE/"S99zzz-orbit").read_bytes().replace(b"\r",b"")}
    for name, data in files.items():
        digest = remote(f"set -eu; cd {ROOT}; umask 077; cat > {name}; sha256sum {name}", data)
        if digest.decode().split()[0]!=hashlib.sha256(data).hexdigest():
            raise RuntimeError("Upload verification failed: "+name)
    remote(f"set -eu; cd {ROOT}; chmod 700 panel init; sh -n init; ./init start; "
           "sleep 2; test /proc/$(cat /tmp/orbit.pid)/exe -ef ./panel")
    remote(f"""set -eu
cd {ROOT}
test ! -e {INIT}
if grep -q ' / [^ ]* ro,' /proc/mounts; then
  mount -o remount,rw /
  trap 'sync; mount -o remount,ro /' EXIT
fi
cp init {INIT}
chmod 755 {INIT}
sync""")
    print("Panel:", f"https://{args.host}:9443/", "Private HA pairing file:",pairing)


if __name__ == "__main__":
    main()
