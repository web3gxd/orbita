from homeassistant.components.button import ButtonEntity
from . import OrbitaEntity


class Item(OrbitaEntity, ButtonEntity):
    async def async_press(self):
        await self.coordinator.send(self.key, "start" if self.key == "client" else "")


async def async_setup_entry(hass, entry, async_add_entities):
    items = [("open","Открыть GPT","microphone"),("close","Закрыть GPT","microphone-off"),
             ("new","Новый чат","chat-plus"),("previous","Предыдущий чат","history"),
             ("client","Запуск клиента","play")]
    if entry.runtime_data.data.get("models"):
        items.append(("restart","Перезапуск Bridge","restart"))
    async_add_entities([Item(entry.runtime_data,*spec) for spec in items])
