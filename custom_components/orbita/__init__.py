"""Local, certificate-pinned client for the Orbita control panel."""
from datetime import timedelta
import asyncio
import logging
import aiohttp
from homeassistant.core import HomeAssistant
from homeassistant.config_entries import ConfigEntry
from homeassistant.exceptions import HomeAssistantError
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.update_coordinator import DataUpdateCoordinator, UpdateFailed
from homeassistant.helpers.entity import DeviceInfo
from homeassistant.helpers.update_coordinator import CoordinatorEntity

DOMAIN = "orbita"
PLATFORMS = ["select", "button", "sensor", "switch", "binary_sensor"]
_LOG = logging.getLogger(__name__)


async def request(hass, config, action=None, value=""):
    path = "/action" if action else "/state"
    try:
        async with asyncio.timeout(18):
            async with async_get_clientsession(hass).post(
                config["url"] + path, json={"a": action or "", "v": value},
                ssl=aiohttp.Fingerprint(bytes.fromhex(config["fingerprint"])),
                allow_redirects=False,
                headers={"Authorization": "Bearer " + config["token"]},
            ) as response:
                if response.status != 200:
                    raise HomeAssistantError(f"Orbita HTTP {response.status}")
                return await response.json()
    except (TimeoutError, aiohttp.ClientError, ValueError, OSError) as exc:
        raise HomeAssistantError("Проверь адрес и сертификат Орбиты") from exc


class Station(DataUpdateCoordinator):
    def __init__(self, hass, entry):
        super().__init__(hass, _LOG, name=DOMAIN, config_entry=entry,
                         update_interval=timedelta(seconds=15))
        self.config = entry.data

    async def _async_update_data(self):
        try:
            return await request(self.hass, self.config)
        except HomeAssistantError as exc:
            raise UpdateFailed(str(exc)) from exc

    async def send(self, key, value=""):
        await request(self.hass, self.config, key, value)
        await self.async_request_refresh()


class OrbitaEntity(CoordinatorEntity):
    _attr_has_entity_name = True

    def __init__(self, station, key, label, icon):
        super().__init__(station)
        self.key = key
        self._attr_name = label
        self._attr_icon = "mdi:" + icon
        self._attr_unique_id = station.config_entry.entry_id + "_" + key
        self._attr_suggested_object_id = "orbita_" + key
        self._attr_device_info = DeviceInfo(
            identifiers={(DOMAIN, station.config_entry.entry_id)},
            name=station.config_entry.title, model=station.data.get("name", "Station"),
            configuration_url=station.config["url"],
        )


async def async_setup_entry(hass: HomeAssistant, entry: ConfigEntry) -> bool:
    station = Station(hass, entry)
    await station.async_config_entry_first_refresh()
    entry.runtime_data = station
    await hass.config_entries.async_forward_entry_setups(entry, PLATFORMS)
    return True


async def async_unload_entry(hass: HomeAssistant, entry: ConfigEntry) -> bool:
    return await hass.config_entries.async_unload_platforms(entry, PLATFORMS)
