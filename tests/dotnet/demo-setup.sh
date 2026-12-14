#!/bin/sh
# demo-setup.sh <feed-port> <http-port> <tls-port> - the M48 demo's steps
# before X (W48-S10, dotnet-demo-smoke): copies tests/dotnet/demo from /mnt
# into ~/demo, points NuGet at the host's feed, runs the tests and builds the
# solution, fetches net-smoke.sh's test CA as ~/ca.pem, and writes the
# ~/.xinitrc whose dwm session runs Demo.Web, demo.ps1 and Demo.View.
# Prints "dndemo: copied", the test summary, "dndemo: built", "dndemo: ca";
# a failing step prints its output and stops. Typed lines stay short this
# way: bash redraws a line longer than the terminal, which garbles its echo.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
set -e
mkdir -p ~/demo
cp -R /mnt/. ~/demo/
printf '<configuration><packageSources><clear /><add key="feed" value="http://10.0.2.2:%s/v3/index.json" allowInsecureConnections="true" /></packageSources></configuration>\n' "$1" > ~/demo/nuget.config
cd ~/demo
echo "dndemo: copied"
dotnet test Demo.Tests --disable-build-servers > ~/test.txt 2>&1 || { cat ~/test.txt; exit 1; }
grep -a 'Passed!' ~/test.txt | sed 's/^ *//; s/ - Demo.Tests.*//'
dotnet build Demo.slnx -nologo -v q --disable-build-servers > ~/build.txt 2>&1 || { cat ~/build.txt; exit 1; }
echo "dndemo: built"
wget -q -O ~/ca.pem "http://host:$2/ca.pem"
echo "dndemo: ca"
cat > ~/.xinitrc <<X
dwm &
dotnet \$HOME/demo/Demo.Web/bin/Debug/net10.0/Demo.Web.dll 8000 host $3 \$HOME/ca.pem > /dev/tty1 2>&1 &
pwsh -NoLogo -NoProfile -File \$HOME/demo/demo.ps1 > /dev/tty1 2>&1 &
exec dotnet \$HOME/demo/Demo.View/bin/Debug/net10.0/linux-musl-x64/Demo.View.dll > /dev/tty1 2>&1
X
