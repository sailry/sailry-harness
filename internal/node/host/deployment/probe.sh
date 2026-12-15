set -eu
install_root="$HOME/.local/lib/$install_package"
install_command="$HOME/.local/bin/$install_package"
install_unit="$HOME/.config/systemd/user/$install_binary.service"
install_data="$HOME/$install_profile"
if test "$(uname -s)" = Darwin; then
  install_unit="$HOME/Library/LaunchAgents/$install_label.plist"
elif test "$(id -u)" = 0; then
  install_command="/usr/local/bin/$install_package"
  install_unit="/etc/systemd/system/$install_binary.service"
  # Older root installations used a system command pointing into HOME.
  if test -e "/usr/local/libexec/$install_package" || test -L "/usr/local/libexec/$install_package" ||
     ! test -L "$install_command" || test "$(readlink "$install_command")" != "$install_root/$install_package"; then
    install_root="/usr/local/libexec/$install_package"
  fi
fi
if test "$install_add" = 1; then
  existing=0
  for path in "$install_root" "$install_data" "$install_command" "$install_unit"; do
    if test -e "$path" || test -L "$path"; then existing=1; fi
  done
  if test "$existing" = 0; then echo fresh; exit 0; fi
  conflict() { echo conflict; exit 0; }
  test -d "$install_root" && ! test -L "$install_root" || conflict
  test -d "$install_data" && ! test -L "$install_data" || conflict
  test -f "$install_unit" && ! test -L "$install_unit" || conflict
  test -L "$install_command" && test "$(readlink "$install_command")" = "$install_root/$install_package" || conflict
  for path in "$install_root/$install_package" "$install_root/$install_binary" "$install_root/python/bin/python3.12"; do
    test -f "$path" && test -x "$path" && ! test -L "$path" || conflict
  done
  if test "$(uname -s)" = Darwin; then
    test "$(/usr/libexec/PlistBuddy -c 'Print :ProgramArguments:0' "$install_unit")" = "$install_root/$install_binary" || conflict
  else
    grep -F -e "ExecStart=\"$install_root/$install_binary\" " -e "ExecStart=$install_root/$install_binary " \
      -e "ExecStart=\"%h/.local/lib/$install_package/$install_binary\" " "$install_unit" >/dev/null || conflict
  fi
fi
"$install_root/python/bin/python3.12" -I - "$install_root" "$install_data" "$install_binary" <<'SAILRY_IDENTITY'
