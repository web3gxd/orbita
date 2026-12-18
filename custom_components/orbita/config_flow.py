from urllib.parse import urlsplit
import voluptuous as vol
from homeassistant import config_entries
from homeassistant.exceptions import HomeAssistantError
from . import DOMAIN, request


class OrbitaFlow(config_entries.ConfigFlow, domain=DOMAIN):
    VERSION = 1

    async def async_step_user(self, user_input=None):
        errors = {}
        if user_input is not None:
            data = dict(user_input)
            data["url"] = data["url"].strip().rstrip("/")
            data["fingerprint"] = data["fingerprint"].replace(":", "").strip().lower()
            data["token"] = data["token"].strip()
            try:
                url = urlsplit(data["url"])
                if (url.scheme != "https" or not url.hostname or url.username
                        or url.password or url.path or url.query or url.fragment
                        or len(bytes.fromhex(data["fingerprint"])) != 32
                        or len(data["token"]) != 64):
                    raise ValueError
                result = await request(self.hass, data)
                if "phase" not in result:
                    raise ValueError
            except (ValueError, HomeAssistantError):
                errors["base"] = "cannot_connect"
            else:
                await self.async_set_unique_id(data["url"])
                self._abort_if_unique_id_configured()
                return self.async_create_entry(title="Орбита", data=data)
        return self.async_show_form(step_id="user", data_schema=vol.Schema({
            vol.Required("url"): str, vol.Required("fingerprint"): str,
            vol.Required("token"): str}), errors=errors)
