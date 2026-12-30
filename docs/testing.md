# Testing with real devices

*[Deutsch](erproben.md)*

The add-on was developed with simulated devices and a real rocker switch. So every real device that somebody connects tells something new, **also if everything works**.

## What helps most

- Actuators that can be operated: Eltako's FSR61NP, FSB61NP, FSR71NP and the series 14 behind a FAM14; PEHA's 451 and 452; any switch, dimmer or blind actuator with a D2 profile
- Radiator valves: Kieback&Peter MD15, Thermokon SAB05 and SAB+, Micropelt MVA, HORA SmartDrive MX and Eltako TF-FKS
- Devices that encrypt, such as rocker switches with EnOcean's PTM 215 or the sensor STM 550
- Sensors of any kind, best with a display or a second device to compare
- Gateways other than the EUL32: USB 300, PioTek's FAM-USB 515 and multigateway, and others with a TCM 310 or TCM 515
- Many devices at the same time, and houses with HomeMatic or MAX! on the same frequency

Please do not test with anything that can do harm if it does the wrong thing: a heater nobody watches, a gate, an awning in the wind.

## What to try

Take one device at a time.

1. **Add it.** Which way of the [guide](guide.md#3-adding-devices) worked, and at which try?
2. **Operate it from openccu-lite**, ten times, with a few seconds in between. Did it obey each time? Was the state right afterwards?
3. **Operate it by hand**, ten times. Did openccu-lite show it?
4. **Blinds:** all the way up and down, then to 50 %, 20 % and 80 %, and a stop on the way. Does it stand where the page says?
5. **Radiator valves:** a set point well above and one well below the temperature of the room. Does it open and close, and how long does that take?
6. **Sensors:** compare the values. Is the device still reachable after a few hours?
7. **Without power:** cut an actuator off and operate it twice. `UNREACH` should be there after about six seconds with a D2 profile, with others after the second order. Once it has power again, `UNREACH` should go: with a D2 profile within a quarter of an hour, with others when it reports something.
8. **Restart openccu-lite.** Is everything as before?

## What to report

Right after a trial, best while you still know what happened: open “If something does not work” on the settings page, as an administrator. Write down there what worked and what did not, choose the device, enter its maker and model, and press “Send the report to busware.de”. **Please do that if everything works, too.** If you would like an answer, say where we can reach you.

If you would rather have others read along, open an [issue](https://github.com/tostmann/iface-eul32/issues/new/choose). The form there asks for the same, and takes the report as a file.

IDs, names and addresses are replaced by numbers in the report, and keys are left out. What stays is the first byte of each ID, which kinds of devices you have, and what they sent when, for instance that a door was opened. “Show the report” lets you read it first. [More about the report](guide.md#the-report)
