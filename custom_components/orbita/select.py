from homeassistant.components.select import SelectEntity
from . import OrbitaEntity


class Choice(OrbitaEntity, SelectEntity):
    def __init__(self, station, key, label, icon, choices):
        super().__init__(station, key, label, icon)
        self.choices = choices
        self._attr_options = list(choices.values())

    @property
    def current_option(self):
        return self.choices.get(self.coordinator.data.get(self.key))

    async def async_select_option(self, option):
        value = next(k for k, v in self.choices.items() if v == option)
        await self.coordinator.send(self.key, value)


async def async_setup_entry(hass, entry, async_add_entities):
    station = entry.runtime_data
    colors = {"rainbow":"Радуга","off":"Выключено","blue":"Синий","green":"Зелёный",
              "white":"Белый","red":"Красный","purple":"Фиолетовый"}
    colors.update({"pulse-"+k:"Пульс · "+v for k,v in list(colors.items())[2:]})
    voices = {v:v.title() for v in "breeze cove ember fathom glimmer juniper maple orbit vale".split()}
    entities = [Choice(station,"led","Кольцо","led-strip",colors),
                Choice(station,"voice","Голос GPT","account-voice",voices)]
    if station.data.get("models"):
        entities.append(Choice(station,"model","Модель","brain",station.data["models"]))
    async_add_entities(entities)
