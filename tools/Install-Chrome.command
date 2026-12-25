#!/bin/zsh
set -eu

chrome="/Applications/Google Chrome.app"
target="$HOME/Applications/Chrome 27.3.app"
if [[ ! -x "$chrome/Contents/MacOS/Google Chrome" ]]; then
    print "Install Google Chrome in /Applications first."
    exit 1
fi
if [[ -e "$target" || -L "$target" ]]; then
    print "Chrome 27.3 already exists. No files were replaced."
    /usr/bin/open -R "$target"
    exit 0
fi

/bin/mkdir -p "$HOME/Applications"
work="$(/usr/bin/mktemp -d "$HOME/Applications/.chrome-273.XXXXXXXX")"
app="$work/Chrome 27.3.app"
/usr/bin/osacompile -o "$app" <<'APPLESCRIPT'
on run
    set state to do shell script "if /usr/bin/pgrep -x 'Google Chrome' >/dev/null; then if /usr/bin/pgrep -f '^/Applications/Google Chrome[.]app/Contents/MacOS/Google Chrome .*--disable-features=AperitifHelpers' >/dev/null; then echo ready; else echo busy; fi; else echo stopped; fi"
    if state is "busy" then
        display dialog "请先在 Chrome 菜单中选择“退出 Google Chrome”，然后重新打开 Chrome 27.3。\n\nQuit Google Chrome completely, then reopen Chrome 27.3." buttons {"OK"} default button 1 with title "Chrome 27.3"
        return
    end if
    do shell script "/usr/bin/open -a '/Applications/Google Chrome.app' --args --disable-features=AperitifHelpers"
end run
APPLESCRIPT

if [[ -f "$chrome/Contents/Resources/app.icns" ]]; then
    /bin/cp "$chrome/Contents/Resources/app.icns" "$app/Contents/Resources/applet.icns"
fi
/usr/bin/codesign --force --sign - --timestamp=none "$app"
/usr/bin/codesign --verify --strict "$app"
/bin/mv -n "$app" "$target"
/bin/rmdir "$work"
print "Installed  ~/Applications/Chrome 27.3.app"
/usr/bin/open -R "$target"
/usr/bin/open "$target"
