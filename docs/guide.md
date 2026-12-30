# Guide

*[Deutsch](anleitung.md)*

1. [Installation](#1-installation)
2. [The gateway](#2-the-gateway)
3. [Adding devices](#3-adding-devices)
4. [Name, room, Control](#4-name-room-control)
5. [What the devices show](#5-what-the-devices-show)
6. [Settings](#6-settings)
7. [Exchanging a device or the gateway](#7-exchanging-a-device-or-the-gateway)
8. [Backup, update, removal](#8-backup-update-removal)
9. [If something does not work](#9-if-something-does-not-work)
10. [Limits](#10-limits)

Words of openccu-lite are in *italics* here, words of the add-on's settings page in “quotation marks”. The pictures show openccu-lite 3.0.3 and a house with simulated devices.

## 1. Installation

You need openccu-lite 3.0.0 or later. The add-on does not work with OpenCCU, RaspberryMatic or the CCU3's own firmware. Only an administrator can install the add-on and set it up.

1. Download the package for your system from the [releases](https://github.com/tostmann/iface-eul32/releases): `aarch64` for a CCU3 and for a Raspberry Pi 3 or 4, `x86_64` for a virtual machine, `armv7l` only for systems with 32 bits. Do not unpack it.
2. Open *Addons* in openccu-lite. At the very bottom, under *Install addon*, choose the file and press *Install*.

   ![At the very bottom of the page Addons: the file is chosen, and next to it is the button Install](img/en/install.png)

3. Choose EnOcean in the list above. Next to it you see whether the add-on is running, and *Settings* opens its settings page.

   ![EnOcean in the list, next to it “Running”, the version and the button Settings](img/en/installed.png)

On the settings page the gateway comes first, then the devices. Every account can look at that page.

## 2. The gateway

The add-on works with EnOcean gateways for 868 MHz that speak ESP3, the serial protocol of EnOcean's TCM modules, at 57600 baud:

| Gateway | Where it is | What to enter as “Serial port or TCP address” |
|---|---|---|
| **EUL32** with “USB-serial emulation” | plugged into the central unit | its port, such as `/dev/serial/by-id/usb-Espressif_USB_JTAG_serial_debug_unit_…-if00` |
| **EUL32** with “EnOcean ↔ TCP Bridge” | somewhere in the network | `tcp://`, its address and port 2329, such as `tcp://192.168.1.20:2329` |
| USB 300, PioTek's FAM-USB 515 and others with a TCM 310 or TCM 515 | plugged into the central unit | its port, such as `/dev/serial/by-id/usb-EnOcean_GmbH_EnOcean_USB_300_…-if00-port0` |
| PioTek's multigateway (MGW), set to USB as it is when new | plugged into the central unit | its port |
| PioTek's multigateway (MGW), set to LAN or WLAN | somewhere in the network | `tcp://`, its address and port 5100, such as `tcp://192.168.1.20:5100` |

The page suggests the serial ports it finds. Tested with: EUL32. If you use another one, [tell us](testing.md) how it goes. Gateways that speak ESP2 do not fit, such as Eltako's FGW14-USB and FAM-USB. The FAM-USB that PioTek sold with ESP3 is not one of them.

**A new EUL32** has no firmware and does nothing. Screw on an antenna for 868 MHz (RP-SMA, not included), plug the stick into your computer, and open [install.busware.de/EUL](https://install.busware.de/EUL/) in a browser that can use serial ports, such as Chrome or Edge. Both firmwares named above are there.

Plug the gateway into the central unit if its radio reaches your devices from there. Through the network everything takes a little longer, with the EUL32 0.1 to 0.2 seconds, now and then more. Radiator valves and room panels can miss an answer that way, and blinds that only know keys stop less precisely.

Enter the port or the address on the settings page, under “Gateway”, and press “Save and connect”:

![Under “Gateway” the field “Serial port or TCP address” says tcp://192.168.1.20:2329, and below it is the button “Save and connect”](img/en/gateway.png)

At its top the page then says “Connected to …” and as which ID the gateway sends:

![In a green frame: “Connected to tcp://192.168.1.20:2329” and “sends as FF:A1:B2:00”, below it the button “Start pairing for a minute”](img/en/connected.png)

If you want to enter another gateway later, “Gateway” is below the devices.

A serial port must belong to this add-on alone. In the network PioTek's multigateway serves one program only and the EUL32 up to four at once. The EUL32 asks none of them for a password: whoever is in your network can listen and send through it.

If the gateway is away for five minutes, openccu-lite shows a message on its status page.

## 3. Adding devices

EnOcean devices differ in how they get to know a gateway. This is where to look:

| Device | Do this |
|---|---|
| Switch and dimming actuators, blind actuators (D2-…), radiator valves (A5-20-…), room panels, many sensors | [Start pairing, press its teach-in key](#devices-that-introduce-themselves) |
| Rocker switches, window contacts, window handles, key card switches | [Press it, then add it from the list](#devices-that-only-send) |
| Eltako's actuators of the series 61, 62, 71 and 14, PEHA's actuators and others without a profile of their own | [Add it, then let it learn the gateway](#actuators-that-learn-a-sender) |
| Whatever only learns rocker switches or window contacts | [Let the add-on play one](#let-the-add-on-play-a-switch) |
| Devices that encrypt | [Tell the add-on the key](#devices-that-encrypt) |

### Devices that introduce themselves

1. Press “Start pairing for a minute”.
2. Press the teach-in key of the device, or do whatever its manual says.
3. The device appears under “Pair a device” with its profile and the result. If it needs an answer from the gateway, it has got it.

   ![Under “Pair a device” stands 05:A1:B2:11 with the profile D2-01-0E and the result “Paired.”](img/en/paired.png)

4. Press “Stop pairing”, or wait until the minute is over. The device is under “Devices” then, called after what it is, and “Name” is open already: give it a name of your own, and its channels too if you like, and press “Save”. A channel without a name of its own is called like the device, with its number or key behind it if there are several.

   ![Under “Devices”, at a switch with a meter, “Name” is open. The fields “Name” and “Channel 1, switch” say Floor lamp, and below them is the button “Save”](img/en/name.png)

Some devices forget the gateway if they are paired a second time. If yours does not obey any more afterwards, pair it once more.

### Devices that only send

1. Press the switch, or open the window.
2. Reload the page. The device is under “Heard, not added yet”, with its ID and the strength of its signal. Devices of your neighbours can be there too.
3. Enter the profile, such as `F6-02-01` for a rocker switch with two rockers, and a name. Press “Add”.

   ![Under “Heard, not added yet” stand a rocker switch and a window contact, each with a profile, a name and the button “Add”](img/en/heard.png)

For rocker switches and window contacts the page suggests a profile. Otherwise it is in the data sheet. “What could it be?” shows what its last telegram means in each profile.

### Actuators that learn a sender

These actuators obey every sender they have learned, and most of them do not say what they are.

1. Operate the actuator at its local input or its key. If it reports what it does, it appears under “Heard, not added yet”.
2. Choose the kind, such as `ELTAKO-SWITCH` or `CENTRAL-BLIND`. [All kinds](devices.md#actuators-without-a-profile-of-their-own-and-switches-the-add-on-plays). For an actuator that never reports, open “Add a device by its sender ID, or without one” and leave the ID empty.
3. Set the actuator to learn, as its manual says. For Eltako's actuators the gateway is what their manuals call a controller, or GFVS.
4. Open “Whom it obeys” at the device and press “Send the teach-in telegram” **once**.

   ![Under “Devices”, at the hall light, “Whom it obeys” is open, with the button “Send the teach-in telegram”](img/en/learn.png)

5. See whether it reports what it does. Without these confirmation telegrams the add-on only knows what it has ordered, not what has happened. On Eltako's FSR61NP and FSR71NP they are off when the actuator is new, and it should switch them on by itself when it learns a controller. If the page still says “It has never sent anything”, switch them on by hand, as its manual says.
6. Blinds: open “Settings” and enter how long the blind takes all the way up and down. The add-on calculates its position from that.

Each device gets a sender ID of its own from the gateway. That is why several channels of an actuator are several devices.

### Radiator valves

Pair them like the other devices that introduce themselves. A valve sleeps nearly all of the time and only listens right after it has reported, every few minutes. So an order takes until then; `ORDER_PENDING` says that it still waits.

Some valves listen for only half a second. With a gateway in the network the answer comes too late now and then; the valve gets it with its next report.

If the valve cannot measure the room well itself, choose a thermometer that this add-on knows under “Thermometer”. Other software can also write the temperature of the room to `ROOM_TEMPERATURE`. If a valve cannot keep a temperature by itself, the add-on does it for it.

### Devices that encrypt

Some devices tell their key when they are paired; then nothing more is to be done. Others have it printed on their label: enter it under “Heard, not added yet”, where the page says that the device encrypts. From its first encrypted telegram on, nothing else counts under its ID, and nothing that somebody has recorded and sends again.

The add-on can also encrypt what it sends to the actuators that learn a sender, if the actuator can learn encrypted sensors. This is under “Encryption” at the device.

### Let the add-on play a switch

Choose one of the kinds `VIRTUAL-…` under “Add a device by its sender ID, or without one”, and leave the ID empty: four keys, a switch with one key for on and one for off, a key that stays pressed, a window contact, or a blind that knows only keys. Then set the other device to learn and operate the new one in openccu-lite. Whatever has learned it obeys it.

## 4. Name, room, Control

New devices are on openccu-lite's page *Control*, under *Unassigned channels*. The tag at the bottom left leads there. The pencil next to it makes rooms; a new openccu-lite has none yet.

Click a device and then the gear in its card, or hold the device for a good second. This is where it gets its room and becomes one of your *Favorites*:

<img src="img/en/assign.png" width="632" alt="The floor lamp with its name and display name; ticked are “In my favorites” and the room Living room">

**The name** can be changed at any time: open “Name” at the device on the settings page. It counts in all of openccu-lite and for everybody. Channels that are called after the device go along, and each can have a name of its own instead. The *Display name in Control* counts only there, and only for your own account.

Then Control looks like this:

![Favorites with six devices: climate and radiator in the bathroom with their temperatures, floor lamp on with 42 W, hall light on, kitchen blind 60 % open, kitchen window open](img/en/control.png)

## 5. What the devices show

- `UNREACH` says that a device is missed. An actuator with a D2 profile is asked after every order; if it does not answer, that takes about six seconds. Others, such as Eltako's, cannot be asked: they are missed after two orders in a row without a confirmation. Sensors are missed when they have been silent for three times as long as usual. Devices that only send when something happens, such as rocker switches, are not watched. `STICKY_UNREACH` stays until somebody confirms it.
- `WORKING` says that an order is on its way, or that the device is still moving or dimming.
- `ON_TIME`, written together with `STATE` or `LEVEL`, switches the device off again after that many seconds. The add-on does that, also if it was restarted in between.
- `RSSI_DEVICE` is the strength of the last telegram: −50 dBm is in the same room, −90 dBm is far away.
- Rocker switches have a channel for each key, with `PRESS_SHORT`, `PRESS_LONG` and `PRESS_LONG_RELEASE`.
- Whoever operates a device by hand has the last word. The add-on shows what the device reports.

## 6. Settings

Each device has them under “Settings”, and they are its `MASTER` paramset too. Some examples: after which time a key press is long, when a device counts as unreachable, a correction for temperature and humidity, how long a blind takes, who keeps the set point of a radiator valve.

“Settings in the device” stand in the actuator itself, such as what it does after a power failure. Most actuators do not tell them, so the page shows what was saved here last.

## 7. Exchanging a device or the gateway

**A device is broken.** Pair the new one, or let it send something if it is a sensor or a switch. Then open “Exchange” at the **old** device and choose the new one. It gets the address, the name and the settings.

**The gateway is broken.** Actuators obey the ID of the gateway they have learned. A new gateway can take over that ID:

1. Switch the old one off. It must not send any more: two gateways with the same ID confuse the actuators.
2. Connect the new one and enter it under “Gateway”.
3. The page says that devices obey another gateway. Press “Send as … from now on”.

An EUL32 takes a new ID as often as you like, older gateways such as the USB 300 ten times only. If a gateway says how often it is still possible, the page shows it.

Devices that were paired with Smart Acknowledge, such as some radiator valves, know the module itself and have to be paired again.

## 8. Backup, update, removal

- The devices, their settings and the keys of devices that encrypt are in openccu-lite's backup. **Whoever has the backup has the keys.** The program itself is not: install the add-on again after a restore.
- Install an update like the first package. The devices, their settings and the last values stay.
- Removing the add-on removes its devices and settings. The actuators still know the gateway.

## 9. If something does not work

| What you see | What it can be |
|---|---|
| “Not connected to …” | Another program uses the port, or the address is wrong. If the gateway is plugged in, choose the port from the list. |
| “the line is open, but no EnOcean gateway answers” | An EUL32 has no firmware yet, or another one. Any other gateway has to speak ESP3, at 57600 baud. If it shows up with two ports, try the other one. |
| A device does not appear under “Heard, not added yet” | Too far away, or no antenna. Try it in the same room. |
| An actuator does not obey | Has it learned the gateway? Press “Send the teach-in telegram” again while it learns. |
| An actuator obeys, but the page does not show what somebody switches by hand | Its confirmation telegrams are switched off. |
| A device is unreachable for a short time, but it did what it was told | EnOcean shares its frequency, 868.3 MHz, with HomeMatic and MAX!. Those can occupy it for more than a second. The add-on asks again after a minute. |
| A blind does not stop where it should | Check the times it takes. Then let it go all the way up once. |
| A radiator valve does nothing | It listens only after it has reported. Wait for one report, or press its key. |

### The report

It says how the gateway and the devices are, what was ordered, heard and sent of late, and what the end of the log is. IDs and names are replaced by numbers, only the first byte of an ID stays, and keys are left out. An administrator finds it on the settings page under “If something does not work”, while no pairing is running. Pass it on soon after something went wrong: it goes back 1000 telegrams at most, and not beyond the last start of the add-on.

**Send it to us:** write down what you have done and what happened, choose the device, and press “Send the report to busware.de”. If you would like an answer, say where we can reach you. The page then shows the number of the report. Name it if you write about it, for example in an [issue](https://github.com/tostmann/iface-eul32/issues).

![Under “If something does not work” the fields “What is wrong”, “With which device”, “Its maker and model” and “Whom to answer”, and below them the button “Send the report to busware.de”](img/en/report.png)

busware makes this add-on. The report goes there over an encrypted connection, together with what you have entered and nothing else. It is used to find the fault. The report itself is deleted after 90 days; our notes on the fault may quote from it. From which internet address it came is not stored.

**Let the add-on send it:** open “Send it by itself” and switch that on. The same report then goes out when a device does not do what it was told, when one cannot be paired, and when the add-on has crashed: a few minutes later, and once a day at most. It is off until you switch it on, and you can switch it off again at any time.

**Pass it on yourself:** “Save it as a file”, read it, and attach it to an [issue](https://github.com/tostmann/iface-eul32/issues). There everybody can read it.

### A telegram we name

Sometimes the quickest way to find a fault is to let a device have a certain telegram. If we ask you for that, an administrator enters it at the device under “Try a telegram”. It goes to this device only, unless it is a key or a contact: those speak to everybody who has learned them. The page then shows what the device answers within ten seconds. Tell us what the device did. A radiator valve or a room panel gets the telegram when it reports next.

## 10. Limits

- The gateway may send for 36 seconds within an hour, that is the rule for this frequency. If the gateway has a TCM 515, the page shows how much of it is used.
- A device that never reports can miss an order without anybody noticing. A blind then stands somewhere else than the add-on believes, until it has been at one of its ends. The same happens when somebody operates it at the wall.
- Not every device behaves as its profile says. Please [report](testing.md) what is different.
