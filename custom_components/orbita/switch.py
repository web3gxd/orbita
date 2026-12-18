from homeassistant.components.switch import SwitchEntity
from . import OrbitaEntity


class Item(OrbitaEntity, SwitchEntity):
    @property
    def available(self):
        return super().available and (self.key != "web" or self.coordinator.data.get("supportsWeb"))

    @property
    def is_on(self):
        return self.coordinator.data.get(self.key)

    async def async_turn_on(self, **kwargs):
        await self.coordinator.send(self.key, "on")

    async def async_turn_off(self, **kwargs):
        await self.coordinator.send(self.key, "off")


async def async_setup_entry(hass, entry, async_add_entities):
    items = [Item(entry.runtime_data,"boot","Автозапуск GPT","power")]
    if entry.runtime_data.data.get("models"):
        items.append(Item(entry.runtime_data,"web","Веб-поиск","web"))
    async_add_entities(items)
