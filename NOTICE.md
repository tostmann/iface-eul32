# Notices

iface-eul32 is © 2026 Dirk Tostmann. You may use, change and pass it on under the GNU General Public License, version 2 or any later version, except for the table of the EnOcean profiles, see below. The text is in the file `LICENSE`. It comes without any warranty.

## EnOcean profiles

The table `src/profiles.json`, which is built into the program, says how the telegrams of a device are read and written. It was generated from the files in which the EnOcean Alliance publishes the EnOcean Equipment Profiles (EEP). It holds positions of bits, ranges, factors and short names, and no text of the specification. The list `docs/devices.md` was made from it. The files themselves are not part of this project.

The specification says of itself (EnOcean Equipment Profiles 3.1, page 3):

> The EnOcean Alliance “EnOcean Equipment Profiles Specification” and the “EnOcean Equipment Profiles definitions” are available free of charge to companies, individuals and institutions for all non‐commercial purposes (including educational research, technical evaluation and development of non‐commercial tools or documentation.)

and

> No part of this specification may be used in development of a product or service for sale without being a participant or promoter member of the EnOcean Alliance and/or joint owner of the appropriate joint IPR.

This add-on is given away for free and is not part of a product that is sold.

The table is therefore not under the GNU General Public License: whoever uses it has to keep to the conditions above. As a special exception, the copyright holder of the program gives you permission to combine it with this table, changed or not, and to pass on the result. If you want to use the table in something that is sold, settle that with the EnOcean Alliance first.

## Go

The program is written in Go, and the runtime and the standard library of Go are part of it:

> Copyright 2009 The Go Authors.
>
> Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met:
>
> * Redistributions of source code must retain the above copyright notice, this list of conditions and the following disclaimer.
> * Redistributions in binary form must reproduce the above copyright notice, this list of conditions and the following disclaimer in the documentation and/or other materials provided with the distribution.
> * Neither the name of Google LLC nor the names of its contributors may be used to endorse or promote products derived from this software without specific prior written permission.
>
> THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

## Names

EnOcean, Eltako, PEHA, HomeMatic, MAX! and the other names of makers and products belong to their owners. They stand here only to say what the add-on works with. None of these companies has had a part in it or has approved it.
