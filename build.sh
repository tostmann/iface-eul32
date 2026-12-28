#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
# Builds the packages: build.sh <directory on this computer>. Needs Docker and nothing else. The same sources give the same packages, byte
# by byte: Go and what packs them are those of the image named here. Where the tests are, they run first.
set -euo pipefail
A=$(cd "$(dirname "$0")" && pwd)
O=${1:?usage: build.sh <local-output-dir>}
V=$(sed -n 's/^const version = "\(.*\)"/\1/p' "$A/src/main.go")
grep -q "\"version\": \"$V\"" "$A/pkg/openccu-lite.json"
grep -q "Version: $V\"" "$A/pkg/rc.d/iface-eul32"
rm -rf "$O/p" "$O/dist"
mkdir -p "$O/p" "$O/cache" "$O/gopath" "$O/dist"
cp -r "$A/pkg/." "$A/LICENSE" "$A/NOTICE.md" "$O/p/"
chmod 755 "$O/p/update_script" "$O/p/rc.d/iface-eul32" "$O/p/www/settings.ccc"
docker run --rm -i --cpus 8 \
  -v "$A:/a:ro" -v "$O:/o" -v "$O/cache:/root/.cache" -v "$O/gopath:/go/pkg/mod" \
  --tmpfs /t:exec,size=1g \
  -w /a/src -e V="$V" -e CGO_ENABLED=0 -e GOFLAGS='-buildvcs=false -mod=readonly' golang:1.26.12-trixie bash -e <<'B'
test -z "$(gofmt -l .)" || { gofmt -d .; exit 1; }
go vet .
export TMPDIR=/t
if ls ./*_test.go > /dev/null 2>&1; then
go test -c -o /t/tests.64 .
GOARCH=386 go test -c -o /t/tests.32 .  # the CCU3's own system has 32 bits
for bits in 64 32; do /t/tests.$bits -test.list . | grep '^Test\|^Fuzz' | sed "s/^/$bits /"; done > /t/all
# every test in a process of its own, eight at a time: one after the other they take ten minutes on a busy machine
xargs -P 8 -L 1 sh -c '/t/tests.$0 -test.v -test.count=1 -test.timeout 300s -test.run "^$1\$" > /t/log.$0.$1 2>&1 || echo $0.$1 >> /t/failed' < /t/all
if [ -s /t/failed ]; then
  for t in $(cat /t/failed); do echo "== $t"; grep -v "^=== " /t/log.$t | tail -c 3000; done
  echo "$(wc -l < /t/failed) of $(wc -l < /t/all) tests failed"; exit 1
fi
busy=$(grep -l 'machine is too busy' /t/log.* | sed 's#^/t/log[.]##' | tr '\n' ' ')
if [ -n "$busy" ]; then echo "not tested, this machine was too busy: $busy"; exit 1; fi  # they judge times, and nobody should take that for passed
echo "$(grep -c '^64' /t/all) tests with 64 bits, $(grep -c '^32' /t/all) with 32, none failed"
echo "left out, they need something that is not here: $(grep -l '^--- SKIP' /t/log.* | sed 's#^/t/log[.]##' | tr '\n' ' ')"
fi
go build -o /o/host .
# Go writes two IDs into a program that also depend on the comments. Without them the packages stay the same when only comments change and no line moves.
program() {  # <package> <GOARCH>
  GOOS=linux GOARCH=$2 GOARM=7 go build -trimpath -ldflags '-s -w -buildid= -B none' -o "/o/eul32-$1" .
}
program armv7l arm
program aarch64 arm64
program x86_64 amd64
for arch in armv7l aarch64 x86_64; do
  cp /o/eul32-$arch /o/p/iface-eul32
  # nothing of the time, the user or the computer goes into a package
  tar -C /o/p --owner=0 --group=0 --mode=u=rwX,go=rX --sort=name --mtime='2026-01-01 00:00 UTC' -cf - . | gzip -n > "/o/dist/iface-eul32-$arch-$V.tar.gz"
  gzip -t "/o/dist/iface-eul32-$arch-$V.tar.gz"
done
B
cd "$O/dist" && for f in *.tar.gz; do sha256sum "$f" | tee "$f.sha256"; done  # openccu-lite compares what it loads with this
[ ! -e "$A/test/sources.sh" ] || echo "sources $("$A/test/sources.sh")"
