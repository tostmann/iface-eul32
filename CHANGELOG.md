# Changelog

## 0.1.0-beta.4

- The report can be sent to us with one button, together with what you write about it. If you switch that on, the add-on also sends it by itself when something goes wrong. Nothing is sent before you do one or the other
- The report has the orders of openccu-lite too, also those that were refused, and says how each device came to know the gateway and whether it was seen to follow an order
- “Try a telegram” lets a device have a telegram that we name, and shows what it answers
- The settings page said of actuators that were added by hand that they obey the ID of the gateway. Now it says that this ID is sent to them, and whether they were taught it
- If the add-on crashes, the next report says where

## 0.1.0-beta.3

- Devices and their channels can get another name on the settings page. It shows the names that openccu-lite has, also those that somebody gave elsewhere
- On the settings page the gateway comes first until it is connected

## 0.1.0-beta.2

The first version for everybody.

- Receives 275 EnOcean profiles, also from devices that encrypt
- Operates 57 of them, and 20 more kinds of devices without a profile of their own: Eltako's actuators, actuators that obey central commands, and rocker switches, window contacts and blinds the add-on plays
- Pairing, settings, the exchange of a broken device or gateway, and a report for the search for faults, all on a page of its own
- Works with gateways that speak ESP3, on USB or in the network: EUL32, USB 300, PioTek's FAM-USB 515 and multigateway (MGW), and others with a TCM 310 or TCM 515
- Packages for openccu-lite with `aarch64`, `x86_64` and `armv7l`

**Tested with:** EUL32 on USB and in the network; one real rocker switch, with an earlier build; simulated sensors, actuators, blinds and valves, over the air. The packages for `aarch64` and `armv7l` ran in openccu-lite 3.0.0 on virtual machines, the one for `x86_64` with a simulated central unit. [How you can help](docs/testing.md)
