# Supported devices

*This list is made from the table that is built into the add-on.*

A device says in its data sheet which EnOcean profile (EEP) it has. If you do not find it there, let the device send something: the settings page shows its telegram and, under “What could it be?”, what that means in each profile.

**Tried with a real device so far:** the rocker switch F6-02-01. The others were checked with simulated ones. If you have one of them, [your report](testing.md) helps.

Every device also has `UNREACH`, `STICKY_UNREACH` and `RSSI_DEVICE` in channel 0. `WORKING` says that an order is on its way.

275 profiles are received, and 57 of them can be operated too. 20 kinds of devices that have no profile of their own come on top.

## Actuators without a profile of their own, and switches the add-on plays

These obey a gateway that they have learned. Choose the kind yourself when you add the device, by its sender ID or without one.

| Kind | What it is | Channels and datapoints |
|---|---|---|
| ELTAKO-SWITCH | Eltako switch (FSR61, FSR71, FSR14 and others, per channel) | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME` |
| ELTAKO-DIMMER | Eltako dimmer (FUD61, FUD71, FUD14 and others) | DIMMER: `LEVEL`, `INHIBIT`, `WORKING`, `ON_TIME` |
| ELTAKO-SOCKET-DIMMER | Eltako dimmer (FSUD-230V) | DIMMER: `LEVEL`, `INHIBIT`, `WORKING`, `ON_TIME` |
| ELTAKO-BLIND | Eltako blind (FSB61, FSB71, FSB14, per channel) | BLIND: `LEVEL`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| ELTAKO-SLATS | Eltako blind with slats (FSB61, FSB71, FSB14, per channel; only those that take tenths of a second) | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| ELTAKO-62-SWITCH | Eltako switch (FL62, FR62) | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME` |
| ELTAKO-62-DIMMER | Eltako dimmer (FD62) | DIMMER: `LEVEL`, `INHIBIT`, `WORKING`, `ON_TIME` |
| ELTAKO-62-BLIND | Eltako blind (FJ62) | BLIND: `LEVEL`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| ELTAKO-62-SLATS | Eltako blind with slats (FJ62) | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| CENTRAL-SWITCH | Switch, by central command (any make that obeys A5-38-08 and reports as A5-11-04 or like a rocker switch, such as PEHA 452 FU 2REG) | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`<br>service messages: `ERROR_ACTUATOR` |
| CENTRAL-DIMMER | Dimmer, by central command (any make that obeys A5-38-08 and reports as A5-11-04 or like a rocker switch, such as PEHA 451 FU-DM UN) | DIMMER: `LEVEL`, `WORKING`, `ON_TIME`, `RAMP_TIME`<br>service messages: `ERROR_ACTUATOR` |
| CENTRAL-BLIND | Blind, by central command (any make that obeys A5-38-08 and reports as A5-11-03, such as PEHA 452 FU-EBIM JR) | BLIND: `LEVEL`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT`<br>service messages: `ERROR_ACTUATOR` |
| CENTRAL-SLATS | Blind with slats, by central command (any make that obeys A5-38-08 and reports as A5-11-03, such as PEHA 452 FU-EBIM JR) | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT`<br>service messages: `ERROR_ACTUATOR` |
| CENTRAL-TIMED-BLIND | Blind that reports nothing, by central command (any make that obeys A5-38-08; the addon calculates where it stands) | BLIND: `LEVEL`, `STOP`, `WORKING`, `DIRECTION` |
| VIRTUAL-KEYS | Virtual rocker switch (four keys for whatever learns a rocker switch) | 4 × KEY: `PRESS_SHORT`, `PRESS_LONG` |
| VIRTUAL-SWITCH | Switch that has learned a rocker (one key for on, one for off) | SWITCH: `STATE`, `ON_TIME` |
| VIRTUAL-HOLD | Key that stays pressed (for whatever runs as long as a key is down) | SWITCH: `STATE`, `ON_TIME` |
| VIRTUAL-CONTACT | Virtual window contact (for whatever has learned a window contact) | SWITCH: `STATE`, `ON_TIME` |
| VIRTUAL-BLIND | Blind that has learned a rocker (one key for up, one for down; the addon calculates where it stands) | BLIND: `LEVEL`, `STOP`, `WORKING`, `DIRECTION` |
| VIRTUAL-SLATS | Blind with slats that has learned a rocker (one key for up, one for down; the addon calculates where it stands) | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION` |

## Profiles that can be operated

| Profile | What it is | Channels and datapoints |
|---|---|---|
| A5-20-01 | Radiator valve | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `VALVE_STATE`, `INTERNAL_TEMPERATURE`, `WINDOW_OPEN`, `ENERGY_INPUT`, `ENERGY_STORED`, `REGULATING`, `ROOM_TEMPERATURE`, `SUMMER_MODE`, `MOUNTING`, `REFERENCE_RUN`, `ORDER_PENDING`<br>service messages: `LOW_BAT`, `ERROR_SENSOR`, `ERROR_OBSTRUCTED`, `ERROR_COVER_OPEN`, `ERROR_RADIO`, `ERROR_ROOM_SENSOR` |
| A5-20-02 | Radiator valve, tells its position only | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `VALVE_STATE`, `REGULATING`, `ROOM_TEMPERATURE`, `ORDER_PENDING`<br>service messages: `ERROR_ROOM_SENSOR` |
| A5-20-03 | Radiator valve | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `VALVE_STATE`, `INTERNAL_TEMPERATURE`, `REGULATING`, `ROOM_TEMPERATURE`, `ORDER_PENDING`<br>service messages: `ERROR_ROOM_SENSOR` |
| A5-20-04 | Radiator valve with display | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `VALVE_STATE`, `INTERNAL_TEMPERATURE`, `FEED_TEMPERATURE`, `BUTTONS_LOCKED`, `REGULATING`, `ROOM_TEMPERATURE`, `SUMMER_MODE`, `MOUNTING`, `REFERENCE_RUN`, `ORDER_PENDING`<br>service messages: `LOW_BAT`, `ERROR_VALVE`, `ERROR_ROOM_SENSOR` |
| A5-20-06 | Radiator valve with dial | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `VALVE_STATE`, `INTERNAL_TEMPERATURE`, `FEED_TEMPERATURE`, `SET_POINT_SHIFT`, `WINDOW_OPEN`, `ENERGY_INPUT`, `ENERGY_STORED`, `REGULATING`, `ROOM_TEMPERATURE`, `SUMMER_MODE`, `REFERENCE_RUN`, `ORDER_PENDING`<br>service messages: `LOW_BAT`, `ERROR_SENSOR`, `ERROR_OBSTRUCTED`, `ERROR_RADIO`, `ERROR_ROOM_SENSOR` |
| D2-01-00 | Switch with meter | SWITCH: `STATE`, `WORKING`, `ON_TIME`<br>POWERMETER: `ENERGY_COUNTER`, `RESET_COUNTER` |
| D2-01-01 | Switch | SWITCH: `STATE`, `WORKING`, `ON_TIME` |
| D2-01-02 | Dimmer with meter | DIMMER: `LEVEL`, `WORKING`, `ON_TIME`, `RAMP_TIME`, `RAMP_STOP`<br>POWERMETER: `ENERGY_COUNTER`, `RESET_COUNTER` |
| D2-01-03 | Dimmer | DIMMER: `LEVEL`, `WORKING`, `ON_TIME`, `RAMP_TIME`, `RAMP_STOP` |
| D2-01-04 | Dimmer with meter | DIMMER: `LEVEL`, `INHIBIT`, `WORKING`, `ON_TIME`, `RAMP_TIME`, `RAMP_STOP`, `RESET_OVERCURRENT`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>service messages: `ERROR_OVERCURRENT` |
| D2-01-05 | Dimmer with meter | DIMMER: `LEVEL`, `INHIBIT`, `WORKING`, `ON_TIME`, `RAMP_TIME`, `RAMP_STOP`, `RESET_OVERCURRENT`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>service messages: `ERROR_OVERCURRENT`, `ERROR_HARDWARE` |
| D2-01-06 | Switch with meter | SWITCH: `STATE`, `WORKING`, `ON_TIME`<br>POWERMETER: `ENERGY_COUNTER`, `RESET_COUNTER` |
| D2-01-07 | Switch | SWITCH: `STATE`, `WORKING`, `ON_TIME` |
| D2-01-08 | Switch with meter | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`, `RESET_OVERCURRENT`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>service messages: `ERROR_OVERCURRENT`, `ERROR_HARDWARE` |
| D2-01-09 | Dimmer with meter | DIMMER: `LEVEL`, `WORKING`, `ON_TIME`, `RAMP_TIME`, `RAMP_STOP`, `RESET_OVERCURRENT`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>service messages: `ERROR_OVERCURRENT`, `ERROR_HARDWARE` |
| D2-01-0A | Switch | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`<br>service messages: `ERROR_POWER_FAILURE` |
| D2-01-0B | Switch with meter | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>service messages: `ERROR_POWER_FAILURE` |
| D2-01-0C | Switch with meter | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`, `RESET_OVERCURRENT`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>PILOT_WIRE: `PILOT_WIRE_MODE`, `WORKING`<br>service messages: `ERROR_OVERCURRENT`, `ERROR_HARDWARE` |
| D2-01-0D | Switch | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME` |
| D2-01-0E | Switch with meter | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER` |
| D2-01-0F | Switch | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME` |
| D2-01-10 | Switch with meter, two outputs | 2 × SWITCH: `STATE`, `WORKING`, `ON_TIME`<br>2 × POWERMETER: `ENERGY_COUNTER`, `RESET_COUNTER` |
| D2-01-11 | Switch, two outputs | 2 × SWITCH: `STATE`, `WORKING`, `ON_TIME` |
| D2-01-12 | Switch, two outputs | 2 × SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME` |
| D2-01-13 | Switch, four outputs | 4 × SWITCH: `STATE`, `WORKING`, `ON_TIME` |
| D2-01-14 | Switch, eight outputs | 8 × SWITCH: `STATE`, `WORKING`, `ON_TIME` |
| D2-01-15 | Switch, four outputs | 4 × SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`<br>service messages: `ERROR_HARDWARE` |
| D2-01-16 | Dimmer, two outputs | 2 × DIMMER: `LEVEL`, `INHIBIT`, `WORKING`, `ON_TIME`, `RAMP_TIME`, `RAMP_STOP` |
| D2-01-17 | Switch with meter | SWITCH: `STATE`, `INHIBIT`, `WORKING`, `ON_TIME`, `RESET_OVERCURRENT`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `RESET_COUNTER`<br>service messages: `ERROR_OVERCURRENT`, `ERROR_HARDWARE` |
| D2-05-00 | Blind | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT`, `ALARM` |
| D2-05-01 | Blind, four outputs | 4 × BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT`, `ALARM` |
| D2-05-02 | Blind | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| D2-05-03 | Blind (of a smart window) | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT`, `ALARM` |
| D2-05-04 | Blind | BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| D2-05-05 | Blind, four outputs | 4 × BLIND: `LEVEL`, `LEVEL_2`, `STOP`, `WORKING`, `DIRECTION`, `INHIBIT` |
| D2-10-00 | Room thermostat with humidity, fan and motion | THERMOSTAT: `ACTUAL_TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT_TEMPERATURE`, `ROOM_MODE`, `COMFORT_TEMPERATURE`, `ECONOMY_TEMPERATURE`, `PRE_COMFORT_TEMPERATURE`, `PROTECTION_TEMPERATURE`, `HEATING`, `COOLING`, `FAN_LEVEL`, `FAN_CENTRAL`, `MOLD_WARNING`, `OCCUPANCY`, `WINDOW_OPEN`, `WARNING_1`, `WARNING_2`, `ORDER_PENDING`<br>MOTION_DETECTOR: `MOTION`<br>service messages: `LOW_BAT` |
| D2-10-01 | Room thermostat | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `ROOM_MODE`, `COMFORT_TEMPERATURE`, `ECONOMY_TEMPERATURE`, `PROTECTION_TEMPERATURE`, `OCCUPANCY`, `WINDOW_OPEN`, `WARNING_1`, `WARNING_2`, `ORDER_PENDING`<br>service messages: `LOW_BAT` |
| D2-10-02 | Room thermostat with motion | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `ROOM_MODE`, `COMFORT_TEMPERATURE`, `ECONOMY_TEMPERATURE`, `OCCUPANCY`, `WINDOW_OPEN`, `WARNING_1`, `WARNING_2`, `ORDER_PENDING`<br>MOTION_DETECTOR: `MOTION`<br>service messages: `LOW_BAT` |
| D2-11-01 | Room thermostat with dial | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-02 | Room thermostat with dial: humidity | THERMOSTAT: `ACTUAL_TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-03 | Room thermostat with dial: fan | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `FAN_SPEED`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-04 | Room thermostat with dial: humidity, fan | THERMOSTAT: `ACTUAL_TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `FAN_SPEED`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-05 | Room thermostat with dial: fan, occupancy | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `FAN_SPEED`, `OCCUPANCY`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-06 | Room thermostat with dial: humidity, fan, occupancy | THERMOSTAT: `ACTUAL_TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `FAN_SPEED`, `OCCUPANCY`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-07 | Room thermostat with dial: occupancy | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `OCCUPANCY`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-11-08 | Room thermostat with dial: humidity, occupancy | THERMOSTAT: `ACTUAL_TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT_TEMPERATURE`, `SET_POINT_SHIFT`, `SET_POINT_BASE`, `SET_POINT_RANGE`, `SHOWS_SET_POINT`, `OCCUPANCY`, `USER_ACTIVITY`, `HEATING_SYMBOL`, `COOLING_SYMBOL`, `WINDOW_SYMBOL`, `ORDER_PENDING` |
| D2-20-00 | Fan | FAN: `LEVEL`, `ON_TIME`, `WORKING`, `FAN_AUTO`, `FAN_DEFAULT`, `OPERATION`, `HUMIDITY_CONTROL`, `HUMIDITY`, `TEMPERATURE_LEVEL`, `ROOM_SIZE`<br>service messages: `ERROR_FILTER`, `ERROR_UNIT` |
| D2-20-01 | Fan | FAN: `LEVEL`, `ON_TIME`, `WORKING`, `FAN_AUTO`, `FAN_DEFAULT`, `OPERATION`, `ROOM_SIZE` |
| D2-20-02 | Fan | FAN: `LEVEL`, `ON_TIME`, `WORKING`, `FAN_AUTO`, `FAN_DEFAULT`, `HUMIDITY_CONTROL`, `ROOM_SIZE` |
| D2-34-00 | Heating actuator | THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `HEATING_STATE`, `SET_POINT_SOURCE`, `SET_POINT_SHIFT`, `PANEL_SET_POINT`, `OVERRIDE_TIME_LEFT`, `OVERRIDE_TIME`, `FOLLOW_PANEL` |
| D2-34-01 | Heating actuator, two outputs | 2 × THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `HEATING_STATE`, `SET_POINT_SOURCE`, `SET_POINT_SHIFT`, `PANEL_SET_POINT`, `OVERRIDE_TIME_LEFT`, `OVERRIDE_TIME`, `FOLLOW_PANEL` |
| D2-34-02 | Heating actuator, eight outputs | 8 × THERMOSTAT: `ACTUAL_TEMPERATURE`, `SET_POINT_TEMPERATURE`, `HEATING_STATE`, `SET_POINT_SOURCE`, `SET_POINT_SHIFT`, `PANEL_SET_POINT`, `OVERRIDE_TIME_LEFT`, `OVERRIDE_TIME`, `FOLLOW_PANEL` |
| D2-50-00 | Ventilation unit | VENTILATION: `VENTILATION_MODE`, `START_TIMER`, `TIMER_MODE`, `OUTDOOR_TEMPERATURE`, `SUPPLY_TEMPERATURE`, `SUPPLY_AIR_FLOW`, `EXHAUST_AIR_FLOW`, `SUPPLY_FAN_SPEED`, `EXHAUST_FAN_SPEED`, `AIR_QUALITY_1`, `SUPPLY_FLAP_OPEN`, `EXHAUST_FLAP_OPEN`, `DRAIN_HEATER`, `DEFROSTING`, `COOLING_PROTECTION`, `OPERATING_HOURS`, `INFO_BITS`, `FAULT_BITS`<br>service messages: `ERROR_FILTER`, `ERROR_UNIT` |
| D2-50-01 | Ventilation unit | VENTILATION: `VENTILATION_MODE`, `START_TIMER`, `TIMER_MODE`, `OUTDOOR_TEMPERATURE`, `SUPPLY_TEMPERATURE`, `SUPPLY_AIR_FLOW`, `EXHAUST_AIR_FLOW`, `SUPPLY_FAN_SPEED`, `EXHAUST_FAN_SPEED`, `AIR_QUALITY_1`, `SUPPLY_FLAP_OPEN`, `EXHAUST_FLAP_OPEN`, `DRAIN_HEATER`, `DEFROSTING`, `COOLING_PROTECTION`, `OUTDOOR_AIR_HEATER`, `OPERATING_HOURS`, `INFO_BITS`, `FAULT_BITS`<br>service messages: `ERROR_FILTER`, `ERROR_UNIT` |
| D2-50-10 | Ventilation unit for several rooms | VENTILATION: `VENTILATION_MODE`, `START_TIMER`, `TIMER_MODE`, `OUTDOOR_TEMPERATURE`, `SUPPLY_TEMPERATURE`, `INDOOR_TEMPERATURE`, `EXHAUST_TEMPERATURE`, `SUPPLY_AIR_FLOW`, `EXHAUST_AIR_FLOW`, `SUPPLY_FAN_SPEED`, `EXHAUST_FAN_SPEED`, `AIR_QUALITY_1`, `AIR_QUALITY_2`, `DEFROSTING`, `COOLING_PROTECTION`, `OUTDOOR_AIR_HEATER`, `SUPPLY_AIR_HEATER`, `WEEKLY_PROGRAM`, `ROOM_CONTROL`, `OPERATING_HOURS`, `DIGITAL_INPUTS`, `DIGITAL_OUTPUTS`, `INFO_BITS`, `FAULT_BITS`<br>service messages: `ERROR_FILTER`, `ERROR_UNIT` |
| D2-50-11 | Ventilation unit for several rooms | VENTILATION: `VENTILATION_MODE`, `START_TIMER`, `TIMER_MODE`, `BYPASS_OPEN`, `FIREPLACE_MODE`, `OUTDOOR_TEMPERATURE`, `SUPPLY_TEMPERATURE`, `INDOOR_TEMPERATURE`, `EXHAUST_TEMPERATURE`, `SUPPLY_AIR_FLOW`, `EXHAUST_AIR_FLOW`, `SUPPLY_FAN_SPEED`, `EXHAUST_FAN_SPEED`, `AIR_QUALITY_1`, `AIR_QUALITY_2`, `DEFROSTING`, `COOLING_PROTECTION`, `OUTDOOR_AIR_HEATER`, `SUPPLY_AIR_HEATER`, `WEEKLY_PROGRAM`, `ROOM_CONTROL`, `OPERATING_HOURS`, `DIGITAL_INPUTS`, `DIGITAL_OUTPUTS`, `INFO_BITS`, `FAULT_BITS`<br>service messages: `ERROR_FILTER`, `ERROR_UNIT` |
| D2-A0-01 | Water valve | SWITCH: `STATE`, `WORKING`, `ON_TIME` |

## Profiles that are received

| Profile | What it is | Channels and datapoints |
|---|---|---|
| A5-02-01 | Temperature sensor, −40 to 0 °C | WEATHER: `TEMPERATURE` |
| A5-02-02 | Temperature sensor, −30 to 10 °C | WEATHER: `TEMPERATURE` |
| A5-02-03 | Temperature sensor, −20 to 20 °C | WEATHER: `TEMPERATURE` |
| A5-02-04 | Temperature sensor, −10 to 30 °C | WEATHER: `TEMPERATURE` |
| A5-02-05 | Temperature sensor, 0 to 40 °C | WEATHER: `TEMPERATURE` |
| A5-02-06 | Temperature sensor, 10 to 50 °C | WEATHER: `TEMPERATURE` |
| A5-02-07 | Temperature sensor, 20 to 60 °C | WEATHER: `TEMPERATURE` |
| A5-02-08 | Temperature sensor, 30 to 70 °C | WEATHER: `TEMPERATURE` |
| A5-02-09 | Temperature sensor, 40 to 80 °C | WEATHER: `TEMPERATURE` |
| A5-02-0A | Temperature sensor, 50 to 90 °C | WEATHER: `TEMPERATURE` |
| A5-02-0B | Temperature sensor, 60 to 100 °C | WEATHER: `TEMPERATURE` |
| A5-02-10 | Temperature sensor, −60 to 20 °C | WEATHER: `TEMPERATURE` |
| A5-02-11 | Temperature sensor, −50 to 30 °C | WEATHER: `TEMPERATURE` |
| A5-02-12 | Temperature sensor, −40 to 40 °C | WEATHER: `TEMPERATURE` |
| A5-02-13 | Temperature sensor, −30 to 50 °C | WEATHER: `TEMPERATURE` |
| A5-02-14 | Temperature sensor, −20 to 60 °C | WEATHER: `TEMPERATURE` |
| A5-02-15 | Temperature sensor, −10 to 70 °C | WEATHER: `TEMPERATURE` |
| A5-02-16 | Temperature sensor, 0 to 80 °C | WEATHER: `TEMPERATURE` |
| A5-02-17 | Temperature sensor, 10 to 90 °C | WEATHER: `TEMPERATURE` |
| A5-02-18 | Temperature sensor, 20 to 100 °C | WEATHER: `TEMPERATURE` |
| A5-02-19 | Temperature sensor, 30 to 110 °C | WEATHER: `TEMPERATURE` |
| A5-02-1A | Temperature sensor, 40 to 120 °C | WEATHER: `TEMPERATURE` |
| A5-02-1B | Temperature sensor, 50 to 130 °C | WEATHER: `TEMPERATURE` |
| A5-02-20 | Temperature sensor, −10 to 41.2 °C | WEATHER: `TEMPERATURE` |
| A5-02-30 | Temperature sensor, −40 to 62.3 °C | WEATHER: `TEMPERATURE` |
| A5-04-01 | Temperature and humidity sensor, 0 to 40 °C | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY` |
| A5-04-02 | Temperature and humidity sensor, −20 to 60 °C | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY` |
| A5-04-03 | Temperature and humidity sensor, −20 to 60 °C | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY` |
| A5-04-04 | Temperature and humidity sensor, −40 to 120 °C | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY` |
| A5-05-01 | Air pressure sensor | WEATHER: `AIR_PRESSURE` |
| A5-06-01 | Brightness sensor, 300 to 60000 lx | LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-06-02 | Brightness sensor, 0 to 1020 lx | LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-06-03 | Brightness sensor, 0 to 1000 lx | LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-06-04 | Brightness sensor for a facade | LUXMETER: `ILLUMINATION`<br>WEATHER: `TEMPERATURE`<br>service messages: `BATTERY_LEVEL`, `LOW_BAT` |
| A5-06-05 | Brightness sensor, 0 to 10200 lx | LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-07-01 | Motion detector | MOTION_DETECTOR: `MOTION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-07-02 | Motion detector | MOTION_DETECTOR: `MOTION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-07-03 | Motion detector with brightness | MOTION_DETECTOR: `MOTION`, `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-08-01 | Motion detector with brightness and temperature, 0 to 51 °C | MOTION_DETECTOR: `MOTION`, `ILLUMINATION`<br>WEATHER: `TEMPERATURE`<br>BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-08-02 | Motion detector with brightness and temperature, 0 to 51 °C | MOTION_DETECTOR: `MOTION`, `ILLUMINATION`<br>WEATHER: `TEMPERATURE`<br>BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-08-03 | Motion detector with brightness and temperature, −30 to 50 °C | MOTION_DETECTOR: `MOTION`, `ILLUMINATION`<br>WEATHER: `TEMPERATURE`<br>BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-09-02 | Carbon monoxide sensor | AIR_QUALITY: `CARBON_MONOXIDE_CONCENTRATION`<br>WEATHER: `TEMPERATURE`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-09-04 | Carbon dioxide sensor | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY` |
| A5-09-05 | Sensor for volatile organic compounds | AIR_QUALITY: `VOC_CONCENTRATION`, `VOC_SUBSTANCE` |
| A5-09-06 | Radon sensor | AIR_QUALITY: `RADON_ACTIVITY` |
| A5-09-07 | Particle sensor | AIR_QUALITY: `MASS_CONCENTRATION_PM_10`, `MASS_CONCENTRATION_PM_2_5`, `MASS_CONCENTRATION_PM_1` |
| A5-09-08 | Carbon dioxide sensor | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION` |
| A5-09-09 | Carbon dioxide sensor | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_POWER_FAILURE` |
| A5-09-0A | Hydrogen sensor | AIR_QUALITY: `HYDROGEN_CONCENTRATION`<br>WEATHER: `TEMPERATURE`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-09-0B | Radioactivity sensor | AIR_QUALITY: `RADIATION_DOSE_RATE`, `RADIATION_COUNT_RATE`, `RADIOACTIVITY_PER_LITRE`, `RADIOACTIVITY_PER_KILOGRAM`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-09-0C | Sensor for volatile organic compounds | AIR_QUALITY: `VOC_CONCENTRATION`, `VOC_MASS_CONCENTRATION`, `VOC_SUBSTANCE` |
| A5-09-0D | Air quality sensor | AIR_QUALITY: `AIR_QUALITY`, `VOC_LEVEL`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `TEMPERATURE_COMFORT`, `HUMIDITY_COMFORT` |
| A5-10-01 | Room panel: temperature, set point dial, fan, button | WEATHER: `TEMPERATURE`, `SET_POINT`, `FAN_SPEED`<br>BUTTON: `PRESS_SHORT` |
| A5-10-02 | Room panel: temperature, set point dial, fan, slide switch | WEATHER: `TEMPERATURE`, `SET_POINT`, `FAN_SPEED`, `SLIDE_SWITCH` |
| A5-10-03 | Room panel: temperature, set point dial | WEATHER: `TEMPERATURE`, `SET_POINT` |
| A5-10-04 | Room panel: temperature, set point dial, fan | WEATHER: `TEMPERATURE`, `SET_POINT`, `FAN_SPEED` |
| A5-10-05 | Room panel: temperature, set point dial, button | WEATHER: `TEMPERATURE`, `SET_POINT`<br>BUTTON: `PRESS_SHORT` |
| A5-10-06 | Room panel: temperature, set point dial, slide switch | WEATHER: `TEMPERATURE`, `SET_POINT`, `SLIDE_SWITCH` |
| A5-10-07 | Room panel: temperature, fan | WEATHER: `TEMPERATURE`, `FAN_SPEED` |
| A5-10-08 | Room panel: temperature, fan, button | WEATHER: `TEMPERATURE`, `FAN_SPEED`<br>BUTTON: `PRESS_SHORT` |
| A5-10-09 | Room panel: temperature, fan, slide switch | WEATHER: `TEMPERATURE`, `FAN_SPEED`, `SLIDE_SWITCH` |
| A5-10-0A | Room panel: temperature, set point dial, contact | WEATHER: `TEMPERATURE`, `SET_POINT`<br>SHUTTER_CONTACT: `STATE` |
| A5-10-0B | Room panel: temperature, contact | WEATHER: `TEMPERATURE`<br>SHUTTER_CONTACT: `STATE` |
| A5-10-0C | Room panel: temperature, button | WEATHER: `TEMPERATURE`<br>BUTTON: `PRESS_SHORT` |
| A5-10-0D | Room panel: temperature, slide switch | WEATHER: `TEMPERATURE`, `SLIDE_SWITCH` |
| A5-10-10 | Room panel: temperature, humidity, set point dial, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT`<br>BUTTON: `PRESS_SHORT` |
| A5-10-11 | Room panel: temperature, humidity, set point dial, slide switch | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT`, `SLIDE_SWITCH` |
| A5-10-12 | Room panel: temperature, humidity, set point dial | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT` |
| A5-10-13 | Room panel: temperature, humidity, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>BUTTON: `PRESS_SHORT` |
| A5-10-14 | Room panel: temperature, humidity, slide switch | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SLIDE_SWITCH` |
| A5-10-15 | Room panel: temperature, set point dial, −10 to 41.2 °C | WEATHER: `TEMPERATURE`, `SET_POINT` |
| A5-10-16 | Room panel: temperature, set point dial, button, −10 to 41.2 °C | WEATHER: `TEMPERATURE`, `SET_POINT`<br>BUTTON: `PRESS_SHORT` |
| A5-10-17 | Room panel: temperature, button, −10 to 41.2 °C | WEATHER: `TEMPERATURE`<br>BUTTON: `PRESS_SHORT` |
| A5-10-18 | Room panel: temperature, set point, fan, brightness, button | WEATHER: `TEMPERATURE`, `SET_POINT_TEMPERATURE`, `FAN_SPEED`<br>LUXMETER: `ILLUMINATION`<br>BUTTON: `PRESS_SHORT` |
| A5-10-19 | Room panel: temperature, humidity, set point, fan, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT_TEMPERATURE`, `FAN_SPEED`<br>BUTTON: `PRESS_SHORT` |
| A5-10-1A | Room panel: temperature, set point, fan, button | WEATHER: `TEMPERATURE`, `SET_POINT_TEMPERATURE`, `FAN_SPEED`<br>BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-10-1B | Room panel: temperature, fan, brightness, button | WEATHER: `TEMPERATURE`, `FAN_SPEED`<br>LUXMETER: `ILLUMINATION`<br>BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-10-1C | Room panel: temperature, fan, brightness, set point brightness, button | WEATHER: `TEMPERATURE`, `FAN_SPEED`<br>LUXMETER: `ILLUMINATION`, `ILLUMINATION_SET_POINT`<br>BUTTON: `PRESS_SHORT` |
| A5-10-1D | Room panel: temperature, humidity, set point humidity, fan, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `HUMIDITY_SET_POINT`, `FAN_SPEED`<br>BUTTON: `PRESS_SHORT` |
| A5-10-1E | Room panel: temperature, fan, brightness, button | WEATHER: `TEMPERATURE`, `FAN_SPEED`<br>LUXMETER: `ILLUMINATION`<br>BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-10-1F | Room panel: temperature, set point dial, fan, button (second button: nobody present) | WEATHER: `TEMPERATURE`, `SET_POINT`, `FAN_SPEED`<br>2 × BUTTON: `PRESS_SHORT` |
| A5-10-20 | Room panel: temperature, set point dial, heating mode, operated by hand | WEATHER: `TEMPERATURE`, `SET_POINT`, `HEATING_MODE`, `USER_ACTIVITY`<br>service messages: `LOW_BAT` |
| A5-10-21 | Room panel: temperature, humidity, set point dial, heating mode, operated by hand | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT`, `HEATING_MODE`, `USER_ACTIVITY`<br>service messages: `LOW_BAT` |
| A5-10-22 | Room panel: temperature, humidity, set point dial, fan | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT`, `FAN_SPEED` |
| A5-10-23 | Room panel: temperature, humidity, set point dial, fan, occupancy | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `SET_POINT`, `FAN_SPEED`, `OCCUPANCY` |
| A5-11-01 | Lighting controller, status | LUXMETER: `ILLUMINATION`, `ILLUMINATION_SET_POINT_LEVEL`, `LEVEL`, `STATE`, `OCCUPANCY`, `DAYLIGHT_HARVESTING`<br>SHUTTER_CONTACT: `STATE` |
| A5-11-02 | Temperature controller, status | CONTROLLER: `CONTROL_VALUE`, `SET_POINT_TEMPERATURE`, `FAN_SPEED`, `FAN_AUTOMATIC`, `CONTROLLER_MODE`, `CONTROLLER_OVERRIDE`, `ENERGY_HOLD_OFF`, `ROOM_OCCUPANCY`<br>service messages: `ERROR_ALARM` |
| A5-11-03 | Blind, status | BLIND_STATUS: `LEVEL`, `ANGLE`, `MOVEMENT`, `END_POSITION`<br>service messages: `ERROR_ACTUATOR` |
| A5-11-04 | Lighting, status | LIGHT_STATUS: `STATE`, `LEVEL`, `OPERATING_HOURS`, `RED`, `GREEN`, `BLUE`<br>POWERMETER: `POWER`, `ENERGY_COUNTER`, `CURRENT`, `VOLTAGE`<br>service messages: `ERROR_ACTUATOR` |
| A5-11-05 | Two switches, status | 2 × SWITCH_STATUS: `STATE` |
| A5-12-00 | Counter | COUNTER: `COUNTER`, `COUNTER_RATE` |
| A5-12-01 | Electricity meter (one channel for each tariff) | POWERMETER: `POWER`, `ENERGY_COUNTER` |
| A5-12-02 | Gas meter | GAS_METER: `GAS_VOLUME`, `GAS_FLOW` |
| A5-12-03 | Water meter | WATER_METER: `WATER_VOLUME`, `WATER_FLOW` |
| A5-12-04 | Scales with temperature | SCALES: `WEIGHT`<br>WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT` |
| A5-12-05 | Position sensor with temperature | WEATHER: `TEMPERATURE`<br>10 × POSITION: `STATE`<br>service messages: `LOW_BAT` |
| A5-12-10 | Current meter | CURRENT_METER: `CURRENT`, `CHARGE_COUNTER` |
| A5-13-01 | Weather station (with sun sensors) | WEATHER: `TEMPERATURE`, `WIND_SPEED`, `RAINING`, `ILLUMINATION`, `NIGHT`<br>LUXMETER: `ILLUMINATION_WEST`, `ILLUMINATION_SOUTH`, `ILLUMINATION_EAST` |
| A5-13-02 | Sun sensor | LUXMETER: `ILLUMINATION_WEST`, `ILLUMINATION_SOUTH`, `ILLUMINATION_EAST` |
| A5-13-05 | Position of the sun | WEATHER: `SUN_ELEVATION`, `SUN_AZIMUTH` |
| A5-13-06 | Geographic position | POSITION: `LATITUDE`, `LONGITUDE` |
| A5-13-07 | Wind sensor | WEATHER: `WIND_SPEED`, `WIND_SPEED_MAX`, `WIND_DIR`<br>service messages: `LOW_BAT` |
| A5-13-08 | Rain sensor (counts since the sensor was started) | WEATHER: `RAIN_COUNTER`<br>service messages: `LOW_BAT` |
| A5-13-10 | Solar radiation sensor | WEATHER: `SOLAR_RADIATION`, `SUN_ELEVATION`, `SUN_AZIMUTH`, `NIGHT` |
| A5-13-11 | Sound level sensor | SOUND_SENSOR: `SOUND_LEVEL`, `SOUND_LEVEL_MAX`, `SOUND_DIRECTION` |
| A5-14-01 | Contact | SHUTTER_CONTACT: `STATE`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-02 | Contact with brightness | SHUTTER_CONTACT: `STATE`<br>LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-03 | Contact with vibration | SHUTTER_CONTACT: `STATE`<br>VIBRATION_SENSOR: `VIBRATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-04 | Contact with vibration, brightness | SHUTTER_CONTACT: `STATE`<br>VIBRATION_SENSOR: `VIBRATION`<br>LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-05 | Vibration sensor | VIBRATION_SENSOR: `VIBRATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-06 | Vibration sensor with brightness | VIBRATION_SENSOR: `VIBRATION`<br>LUXMETER: `ILLUMINATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-07 | Door contact with lock | SHUTTER_CONTACT: `STATE`<br>LOCK_SENSOR: `LOCKED`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-08 | Door contact with lock, vibration | SHUTTER_CONTACT: `STATE`<br>LOCK_SENSOR: `LOCKED`<br>VIBRATION_SENSOR: `VIBRATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-09 | Window contact with tilt position | ROTARY_HANDLE_SENSOR: `STATE`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-14-0A | Window contact with tilt position | ROTARY_HANDLE_SENSOR: `STATE`<br>VIBRATION_SENSOR: `VIBRATION`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-20-05 | Ventilation unit (reports only) | VENTILATION: `VENTILATION`, `TIMER`, `FILTER_LEVEL`, `BYPASS`, `FROST_PROTECTION`<br>service messages: `LOW_BAT`, `ERROR_SENSOR`, `ERROR_UNIT`, `ERROR_RADIO`, `ERROR_FILTER` |
| A5-20-10 | Air conditioner (reports only) | AIR_CONDITIONER: `STATE`, `HVAC_MODE`, `FAN_LEVEL`, `VANE_POSITION`, `CONTROL_VALUE`, `ROOM_OCCUPANCY` |
| A5-20-11 | Air conditioner, faults (reports only) | SHUTTER_CONTACT: `STATE`<br>AIR_CONDITIONER: `REMOTE_LOCKED`, `DISABLED_EXTERNALLY`<br>service messages: `ERROR_CODE`, `ERROR_ALARM` |
| A5-20-12 | Temperature controller, input (commands somebody else sends) | CONTROLLER: `CONTROL_VALUE`, `FAN_SPEED`, `SET_POINT_SHIFT`, `CONTROLLER_MODE`, `CONTROLLER_OVERRIDE`, `ENERGY_HOLD_OFF`, `ROOM_OCCUPANCY` |
| A5-30-01 | Contact | SHUTTER_CONTACT: `STATE`<br>service messages: `LOW_BAT` |
| A5-30-02 | Contact | SHUTTER_CONTACT: `STATE` |
| A5-30-03 | Four inputs and temperature | WEATHER: `TEMPERATURE`<br>4 × DIGITAL_INPUT: `STATE` |
| A5-30-04 | Three inputs and a value | ANALOG_INPUT: `VALUE`<br>3 × DIGITAL_INPUT: `STATE` |
| A5-30-05 | Signal transmitter (one short press for each new signal) | BUTTON: `PRESS_SHORT`<br>service messages: `OPERATING_VOLTAGE`, `LOW_BAT` |
| A5-30-06 | Contact | SHUTTER_CONTACT: `STATE` |
| A5-37-01 | Demand response | DEMAND_RESPONSE: `DEMAND_RESPONSE_LEVEL`, `POWER_LIMIT`, `TIMEOUT` |
| A5-38-08 | Dimmer or switch commands (commands somebody else sends, for example a rotary dimmer) | COMMAND_RECEIVER: `STATE`, `LEVEL` |
| A5-38-09 | Extended lighting commands (commands somebody else sends) | COMMAND_RECEIVER: `STATE`, `LEVEL` |
| A5-3F-7F | Raw data bytes (for devices with a maker's own coding) | RAW_DATA: `DATA_BYTE_3`, `DATA_BYTE_2`, `DATA_BYTE_1`, `DATA_BYTE_0` |
| D2-03-00 | Rocker switch, two rockers, encrypted | 4 × KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| D2-03-0A | Push button with battery level | KEY: `PRESS_SHORT`, `PRESS_DOUBLE`, `PRESS_LONG`, `PRESS_LONG_RELEASE`<br>service messages: `BATTERY_LEVEL`, `LOW_BAT` |
| D2-03-10 | Window handle | ROTARY_HANDLE_SENSOR: `STATE` |
| D2-03-20 | Beacon with vibration detection | VIBRATION_SENSOR: `VIBRATION` |
| D2-04-00 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>service messages: `LOW_BAT` |
| D2-04-01 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `HUMIDITY`<br>service messages: `LOW_BAT` |
| D2-04-02 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT` |
| D2-04-03 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT` |
| D2-04-04 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>WEATHER: `TEMPERATURE` |
| D2-04-05 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `TEMPERATURE` |
| D2-04-06 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT` |
| D2-04-07 | Carbon dioxide sensor (up to 2000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>service messages: `LOW_BAT` |
| D2-04-08 | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>service messages: `LOW_BAT` |
| D2-04-09 | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `HUMIDITY`<br>service messages: `LOW_BAT` |
| D2-04-10 | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT` |
| D2-04-1A | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT` |
| D2-04-1B | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>WEATHER: `TEMPERATURE` |
| D2-04-1C | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>WEATHER: `TEMPERATURE` |
| D2-04-1D | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT` |
| D2-04-1E | Carbon dioxide sensor (up to 5000 ppm) | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`, `NIGHT`<br>service messages: `LOW_BAT` |
| D2-06-01 | Window handle with sensors (buttons: right, left) | ROTARY_HANDLE_SENSOR: `STATE`<br>ALARM_SENSOR: `BURGLARY_ALARM`, `PROTECTION_ALARM`, `TILTED`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>MOTION_DETECTOR: `MOTION`, `ILLUMINATION`<br>2 × BUTTON: `PRESS_SHORT`<br>service messages: `BATTERY_LEVEL`, `LOW_BAT` |
| D2-06-11 | Window alarm with tilt detection (is paired with Smart Acknowledge) | SHUTTER_CONTACT: `STATE`<br>ALARM_SENSOR: `BURGLARY_ALARM`, `PROTECTION_ALARM`, `TILTED` |
| D2-06-40 | Lockable window handle | ROTARY_HANDLE_SENSOR: `STATE`<br>LOCK_SENSOR: `LOCKED`, `UNLOCK_REQUEST`<br>service messages: `ERROR_MECHANICS` |
| D2-06-50 | Window sensor for sash and handle | ROTARY_HANDLE_SENSOR: `STATE`<br>HANDLE: `HANDLE_STATE`<br>ALARM_SENSOR: `BURGLARY_ALARM`<br>service messages: `BATTERY_LEVEL`, `LOW_BAT`, `ERROR_SENSOR` |
| D2-07-00 | Mortise lock | LOCK_SENSOR: `BOLT_EXTENDED`, `LATCH_EXTENDED` |
| D2-0A-00 | Three temperature probes, 0 to 80 °C | 3 × WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-0A-01 | Three temperature probes, −20 to 100 °C | 3 × WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-00 | Room sensor: temperature, humidity | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>service messages: `ERROR_SENSOR` |
| D2-14-01 | Room sensor: temperature, humidity, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>2 × BUTTON: `PRESS_SHORT`<br>service messages: `ERROR_SENSOR` |
| D2-14-02 | Room sensor: volatile organic compounds as CO₂ | AIR_QUALITY: `VOC_CO2_EQUIVALENT`<br>service messages: `ERROR_SENSOR` |
| D2-14-03 | Room sensor: temperature, humidity, volatile organic compounds as CO₂ | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`<br>service messages: `ERROR_SENSOR` |
| D2-14-04 | Room sensor: temperature, humidity, brightness | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-05 | Room sensor: temperature, humidity, brightness, volatile organic compounds as CO₂ | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`<br>service messages: `ERROR_SENSOR` |
| D2-14-06 | Room sensor: carbon dioxide | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-07 | Room sensor: temperature, humidity, carbon dioxide | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-08 | Room sensor: temperature, humidity, brightness, carbon dioxide | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-09 | Room sensor: temperature, humidity, volatile organic compounds as CO₂, carbon dioxide | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`, `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-0A | Room sensor: temperature, humidity, brightness, volatile organic compounds as CO₂, carbon dioxide | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`, `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-0B | Room sensor: temperature, humidity, volatile organic compounds | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `VOC_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-0C | Room sensor: carbon dioxide | AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-14-0D | Room sensor: temperature, humidity, volatile organic compounds as CO₂, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`<br>BUTTON: `PRESS_SHORT`<br>service messages: `ERROR_SENSOR` |
| D2-14-0E | Room sensor: temperature, humidity, volatile organic compounds as CO₂, carbon dioxide, button | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`, `CARBON_DIOXIDE_CONCENTRATION`<br>BUTTON: `PRESS_SHORT`<br>service messages: `ERROR_SENSOR` |
| D2-14-0F | Room sensor: temperature, humidity, air pressure | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `AIR_PRESSURE`<br>service messages: `ERROR_SENSOR` |
| D2-14-10 | Room sensor: temperature, humidity, volatile organic compounds as CO₂, presence | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `VOC_CO2_EQUIVALENT`<br>MOTION_DETECTOR: `PRESENCE_DETECTION_STATE`<br>service messages: `ERROR_SENSOR` |
| D2-14-1A | Room sensor: temperature, humidity | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-1B | Room sensor: temperature, humidity, brightness | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-1C | Room sensor: temperature, humidity, air pressure | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `AIR_PRESSURE`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-1D | Room sensor: temperature, humidity, air pressure, brightness | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `AIR_PRESSURE`<br>LUXMETER: `ILLUMINATION`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-20 | Outdoor sensor: temperature, humidity, brightness | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-21 | Outdoor sensor: temperature | WEATHER: `TEMPERATURE`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-22 | Outdoor sensor: temperature, humidity | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-23 | Outdoor sensor: temperature, brightness | WEATHER: `TEMPERATURE`<br>LUXMETER: `ILLUMINATION`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-24 | Outdoor sensor: brightness | LUXMETER: `ILLUMINATION`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-14-25 | Light sensor: brightness, colour temperature | LUXMETER: `ILLUMINATION`, `COLOR_TEMPERATURE`<br>service messages: `ERROR_SENSOR` |
| D2-14-30 | Smoke detector with room climate | SMOKE_DETECTOR: `STATE`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `COMFORT_INDEX`, `ROOM_AIR`<br>service messages: `LOW_BAT`, `ERROR_SENSOR`, `ERROR_MAINTENANCE` |
| D2-14-31 | Carbon monoxide alarm with room climate | ALARM_SENSOR: `STATE`, `CARBON_MONOXIDE_CONCENTRATION`, `CARBON_MONOXIDE_LEVEL`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `COMFORT_INDEX`, `ROOM_AIR`<br>service messages: `LOW_BAT`, `ERROR_SENSOR`, `ERROR_MAINTENANCE` |
| D2-14-40 | Room sensor with acceleration: temperature, humidity, brightness, reason of the telegram, acceleration x, acceleration y, acceleration z | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>ACCELERATION_SENSOR: `ACCELERATION_EVENT`, `ACCELERATION_X`, `ACCELERATION_Y`, `ACCELERATION_Z`<br>service messages: `ERROR_SENSOR` |
| D2-14-41 | Room sensor with acceleration and contact | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>SHUTTER_CONTACT: `STATE`<br>ACCELERATION_SENSOR: `ACCELERATION_EVENT`, `ACCELERATION_X`, `ACCELERATION_Y`, `ACCELERATION_Z`<br>service messages: `ERROR_SENSOR` |
| D2-14-52 | Room sensor: temperature, brightness, presence, sound level | WEATHER: `TEMPERATURE`<br>LUXMETER: `ILLUMINATION`<br>MOTION_DETECTOR: `PRESENCE_DETECTION_STATE`<br>SOUND_SENSOR: `SOUND_LEVEL`<br>service messages: `ERROR_SENSOR` |
| D2-14-53 | Water sensor | WATERDETECTIONSENSOR: `WATER_DETECTED`, `WATER_DETECTED_BEFORE`<br>service messages: `ERROR_SENSOR` |
| D2-14-54 | Water sensor with room climate | WATERDETECTIONSENSOR: `WATER_DETECTED`, `WATER_DETECTED_BEFORE`<br>WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>service messages: `ERROR_SENSOR` |
| D2-14-55 | Power meter | POWERMETER: `POWER`, `CURRENT`, `POWER_FACTOR`<br>service messages: `ERROR_SENSOR` |
| D2-14-56 | Light sensor: brightness, colour temperature, photosynthetic photon flux | LUXMETER: `ILLUMINATION`, `COLOR_TEMPERATURE`, `PHOTON_FLUX_DENSITY`<br>service messages: `ERROR_SENSOR` |
| D2-14-58 | Room sensor: temperature, humidity, brightness, particles up to 10 µm, particles up to 4 µm, particles up to 2.5 µm, particles up to 1 µm, carbon dioxide, volatile organic compounds, sound level | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>AIR_QUALITY: `MASS_CONCENTRATION_PM_10`, `MASS_CONCENTRATION_PM_4`, `MASS_CONCENTRATION_PM_2_5`, `MASS_CONCENTRATION_PM_1`, `CARBON_DIOXIDE_CONCENTRATION`, `VOC_MASS_CONCENTRATION`, `VOC_CONCENTRATION`, `VOC_INDEX`<br>SOUND_SENSOR: `SOUND_LEVEL` |
| D2-14-59 | Room sensor: humidity, temperature, particles up to 10 µm, particles up to 2.5 µm, particles up to 1 µm, formaldehyde, volatile organic compounds, carbon dioxide | WEATHER: `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `TEMPERATURE`<br>AIR_QUALITY: `MASS_CONCENTRATION_PM_10`, `MASS_CONCENTRATION_PM_2_5`, `MASS_CONCENTRATION_PM_1`, `FORMALDEHYDE_CONCENTRATION`, `VOC_CONCENTRATION`, `CARBON_DIOXIDE_CONCENTRATION` |
| D2-14-5A | Light sensor: brightness, colour temperature, flickering | LUXMETER: `ILLUMINATION`, `COLOR_TEMPERATURE`, `FLICKERING`<br>service messages: `ERROR_SENSOR` |
| D2-14-5B | Room sensor: temperature, air pressure, humidity, particles up to 1 µm, particles up to 2.5 µm, particles up to 10 µm, sound level, highest sound level, direction of the sound | WEATHER: `TEMPERATURE`, `AIR_PRESSURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `MASS_CONCENTRATION_PM_1`, `MASS_CONCENTRATION_PM_2_5`, `MASS_CONCENTRATION_PM_10`<br>SOUND_SENSOR: `SOUND_LEVEL`, `SOUND_LEVEL_MAX`, `SOUND_DIRECTION`<br>service messages: `ERROR_SENSOR` |
| D2-14-5C | Room sensor: temperature, humidity, particles up to 10 µm, particles up to 4 µm, particles up to 2.5 µm, particles up to 1 µm, carbon dioxide, volatile organic compounds | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>AIR_QUALITY: `MASS_CONCENTRATION_PM_10`, `MASS_CONCENTRATION_PM_4`, `MASS_CONCENTRATION_PM_2_5`, `MASS_CONCENTRATION_PM_1`, `CARBON_DIOXIDE_CONCENTRATION`, `VOC_MASS_CONCENTRATION`, `VOC_CONCENTRATION`, `VOC_INDEX` |
| D2-14-5D | Room sensor: temperature, humidity, brightness, sound level | WEATHER: `TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`<br>LUXMETER: `ILLUMINATION`<br>SOUND_SENSOR: `SOUND_LEVEL` |
| D2-14-5E | Greenhouse sensor: air pressure, temperature, leaf temperature, humidity, vapour pressure deficit, photosynthetic photon flux, carbon dioxide | WEATHER: `AIR_PRESSURE`, `TEMPERATURE`, `LEAF_TEMPERATURE`, `HUMIDITY`, `DEW_POINT`, `ABS_HUMIDITY`, `VAPOR_PRESSURE_DEFICIT`<br>LUXMETER: `PHOTON_FLUX_DENSITY`<br>AIR_QUALITY: `CARBON_DIOXIDE_CONCENTRATION`<br>service messages: `ERROR_SENSOR` |
| D2-15-00 | People activity counter | MOTION_DETECTOR: `PRESENCE_DETECTION_STATE`, `ACTIVITY_COUNTER`<br>service messages: `LOW_BAT`, `ERROR_SENSOR` |
| D2-32-00 | Current clamp | CURRENT_METER: `CURRENT`<br>service messages: `ERROR_POWER_FAILURE` |
| D2-32-01 | Current clamp | 2 × CURRENT_METER: `CURRENT`<br>service messages: `ERROR_POWER_FAILURE` |
| D2-32-02 | Current clamp | 3 × CURRENT_METER: `CURRENT`<br>service messages: `ERROR_POWER_FAILURE` |
| D2-40-00 | LED controller, status | LIGHT_STATUS: `STATE`, `LEVEL`, `OCCUPANCY`, `DAYLIGHT_HARVESTING`, `DEMAND_RESPONSE` |
| D2-40-01 | LED controller, status | LIGHT_STATUS: `STATE`, `RED`, `GREEN`, `BLUE`, `OCCUPANCY`, `DAYLIGHT_HARVESTING`, `DEMAND_RESPONSE` |
| D2-B0-51 | Water sensor | WATERDETECTIONSENSOR: `WATER_DETECTED` |
| D5-00-01 | Contact | SHUTTER_CONTACT: `STATE` |
| F6-01-01 | Push button | KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| F6-02-01 | Rocker switch, two rockers | 4 × KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| F6-02-02 | Rocker switch, two rockers | 4 × KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| F6-02-03 | Rocker switch for light control (the letters 1 and I mean the same side) | 4 × KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| F6-03-01 | Rocker switch, four rockers | 8 × KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| F6-03-02 | Rocker switch, four rockers | 8 × KEY: `PRESS_SHORT`, `PRESS_LONG`, `PRESS_LONG_RELEASE` |
| F6-04-01 | Key card switch | KEY_CARD_SWITCH: `CARD_INSERTED` |
| F6-05-00 | Wind alarm | WIND_ALARM_SENSOR: `WIND_ALARM`<br>service messages: `LOW_BAT` |
| F6-05-01 | Water sensor | WATERDETECTIONSENSOR: `WATER_DETECTED` |
| F6-05-02 | Smoke detector | SMOKE_DETECTOR: `STATE`<br>service messages: `LOW_BAT` |
| F6-10-00 | Window handle | ROTARY_HANDLE_SENSOR: `STATE` |

## Profiles that are left out

| Why | Profiles |
|---|---|
| a clock telegram; the system has its own time | A5-13-03, A5-13-04 |
| a radio link test between two test devices, no values | A5-3F-00 |
| works with SmartAck, which this version does only for other devices | D2-00-01, D2-11-20 |
| set points or modes that one controller tells another; not offered yet | D2-00-02, D2-60-01, D2-60-03 |
| expects questions or answers that this version does not send | D2-02-00, D2-02-01, D2-02-02, D2-10-30, D2-10-31, D2-10-32, D2-12-00, D2-31-00, D2-31-01, D2-41-00, D2-70-00, D2-70-01 |
| an actuator that this version cannot operate | D2-05-06, D2-06-10, D2-06-20, D2-30-00, D2-30-01, D2-30-02, D2-30-03, D2-30-04, D2-30-05, D2-30-06, D2-33-00, D2-34-10, D2-35-00, D2-60-02 |
| an electronic lock that also reports who used it; not offered yet | D2-07-01 |
| the official files contradict each other about it | D2-14-50, D2-14-51, D2-B1-00 |
| a light with four lamps and eight presence sensors; not offered yet | D2-14-57 |
| indexes that a probe calculates from its readings; not offered yet | D2-60-00 |
| coding of the ERP2 radio standard, which an 868 MHz gateway does not receive; the same devices arrive as F6-02-01, F6-04-01 or F6-10-00 | F6-02-04, F6-04-02, F6-10-01 |
