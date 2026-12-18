from homeassistant.components.binary_sensor import BinarySensorEntity
from . import OrbitaEntity


class Item(OrbitaEntity, BinarySensorEntity):
    @property
    def is_on(self):
        return self.coordinator.data.get(self.key)


async def async_setup_entry(hass, entry, async_add_entities):
    async_add_entities([Item(entry.runtime_data,"connected","Клиент GPT","chat"),
                        Item(entry.runtime_data,"bridge","Quasar Bridge","connection")])
