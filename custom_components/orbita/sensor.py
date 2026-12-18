from homeassistant.components.sensor import SensorEntity
from . import OrbitaEntity


class Item(OrbitaEntity, SensorEntity):
    @property
    def native_value(self):
        return self.coordinator.data.get(self.key)


async def async_setup_entry(hass, entry, async_add_entities):
    async_add_entities([Item(entry.runtime_data,"phase","Режим GPT","microphone"),
                        Item(entry.runtime_data,"signal","Wi-Fi, дБм","wifi"),
                        Item(entry.runtime_data,"free","Свободно, МБ","harddisk")])
