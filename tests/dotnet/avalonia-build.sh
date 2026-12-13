#!/bin/sh
# avalonia-build.sh <feed-port> - avalonia-smoke's steps on Burrow (W48-S09):
# copies tests/dotnet/avalonia from /mnt into ~/av, points NuGet at the
# host's feed on <feed-port>, builds avdemo into ~/avout and writes the
# ~/.xinitrc that runs it under dwm. Prints "avalonia: copied", then
# "avalonia: built" or the build's output. Typed lines stay short this way:
# bash redraws a line longer than the terminal's width, which garbles its echo.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S09).
set -e
mkdir -p ~/av
cp /mnt/Program.cs /mnt/avdemo.csproj ~/av/
printf '<configuration><packageSources><clear /><add key="feed" value="http://10.0.2.2:%s/v3/index.json" allowInsecureConnections="true" /></packageSources></configuration>\n' "$1" > ~/av/nuget.config
echo "avalonia: copied"
if dotnet build ~/av -nologo -v q --disable-build-servers -o ~/avout > ~/avbuild.txt 2>&1; then
  echo "avalonia: built"
else
  cat ~/avbuild.txt
  exit 1
fi
printf '%s\n' 'dwm &' 'exec dotnet $HOME/avout/avdemo.dll > /dev/tty1 2>&1' > ~/.xinitrc
