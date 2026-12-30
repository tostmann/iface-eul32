# iface-eul32

EnOcean for [openccu-lite](https://openccu-lite.de). Rocker switches, sensors, actuators, blinds and radiator valves become devices of an interface of their own, `EnOcean`. This is how they look on openccu-lite's page *Control*, here with simulated devices:

![Favorites on the page Control: a climate sensor, a radiator valve, a floor lamp, a light, a blind and a window contact](docs/img/en/control.png)

It works with EnOcean gateways that speak ESP3, the serial protocol of EnOcean's TCM modules, on USB or in the network: the [EUL32](https://busware.de/products/eul/), the USB 300, PioTek's FAM-USB 515 and multigateway (MGW), and others with a TCM 310 or TCM 515.

**Tested with:** EUL32, on USB and in the network.

Deutsch: [Anleitung mit Bildern](docs/anleitung.md) · [Geräte erproben](docs/erproben.md)

> **Beta.** Checked with a real rocker switch and with simulated sensors, actuators, blinds and valves, over the air. Now it is the turn of real devices: [tell us how yours do](docs/testing.md).

## What it does

- Receives 275 EnOcean profiles, also from devices that encrypt.
- Operates switches and dimmers (D2-01), blinds (D2-05), radiator valves (A5-20), room panels, fans, ventilation units, heating actuators and a water valve: 57 profiles.
- Operates actuators that have no profile of their own: Eltako's series 61, 62, 71 and 14, and others that obey central commands (A5-38-08), such as PEHA's.
- Plays a rocker switch or a window contact for whatever learns only those.
- Shows what a device reports, not only what it was told. Where a device reports nothing, it shows what was ordered or calculated. An order without a confirmation goes out again, and a device that does not answer is reported as unreachable.
- Lets another device take the place of a broken one, and a new gateway the place of the old one, without setting everything up again.
- Has a page of its own to pair, name and set the devices.
- Connects to openccu-lite itself and to the gateway you enter, and to nothing else unless you send us a report.

[All supported devices](docs/devices.md)

## What it does not do

- Coloured light and scenes (A5-38-09), air conditioners through an IntesisBox (A5-20-10), Eltako's FHK, FRGBW and FMP3, and the second channel of the FMS61
- Devices that encrypt in both directions
- More than one gateway
- Pairing by QR code, remote commissioning
- Taking over devices from other add-ons

## What you need

- openccu-lite 3.0.0 or later. The add-on does not work with OpenCCU, RaspberryMatic or the CCU3's own firmware
- an EnOcean gateway for 868 MHz that speaks ESP3, plugged into the central unit or somewhere in the network: [which one, and what to enter](docs/guide.md#2-the-gateway)

## Installation

1. Download the package for your system from the [releases](https://github.com/tostmann/iface-eul32/releases): `aarch64` for a CCU3 and for a Raspberry Pi 3 or 4, `x86_64` for a virtual machine.
2. In openccu-lite, open *Addons*, choose the file under *Install addon* at the very bottom, and press *Install*.
3. Choose EnOcean in the list there and open its *Settings*.

The [guide](docs/guide.md#1-installation) shows this with pictures, and how to set up the gateway and the devices.

`armv7l` is for systems with 32 bits only.

## If something does not work

Write down on the settings page what is wrong, and press “Send the report to busware.de”. The report says what was ordered, heard and sent of late. IDs and names are replaced by numbers in it, only the first byte of an ID stays, and keys are left out. You can also save it as a file and attach it to an [issue](https://github.com/tostmann/iface-eul32/issues).

If you like, the add-on sends the report by itself when something goes wrong. That is off until you switch it on. [More about the report](docs/guide.md#the-report)

## Building it

`./build.sh <directory>` builds all packages, and needs Docker. The same sources give the same packages, byte by byte: the version of Go is fixed there, too.

The table of the profiles, `src/profiles.json`, is generated, and the generator is not part of this repository. If something in the table is wrong, please open an [issue](https://github.com/tostmann/iface-eul32/issues).

## Licence

GPL-2.0-or-later, see [LICENSE](LICENSE), with two exceptions. The table of the profiles, `src/profiles.json`, is free for non-commercial purposes only: read [NOTICE.md](NOTICE.md) before you use it in something that is sold. The pictures in `docs/img` show openccu-lite's interface and symbols made by others: see [docs/img/README.md](docs/img/README.md).
