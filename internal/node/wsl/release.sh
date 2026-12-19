set -eu
umask 077
install_phase='preflight checks'
install_cleanup() {
  install_status=$?
  if test "${install_update:-0}" = 1 && test "$install_status" != 0 && test -n "$install_phase"; then
    printf 'Host update failed during %s\n' "$install_phase" >&2 || :
  fi
  if test -n "$install_stage"; then rm -rf -- "$install_stage"; fi
}
install_stage=''
trap install_cleanup EXIT
command -v curl >/dev/null
command -v bash >/dev/null
install_stage="$(mktemp -d "${TMPDIR:-/tmp}/sailry-bootstrap-XXXXXX")"
install_phase='installer download'
install_release="$install_downloads/v$install_version"
for install_asset in install-host.sh SHA256SUMS-installer; do
  curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
    "$install_release/$install_asset" --output "$install_stage/$install_asset"
done
install_phase='installer verification'
install_expected="$(awk '$2 == "install-host.sh" || $2 == "./install-host.sh" {print $1}' "$install_stage/SHA256SUMS-installer")"
test "${#install_expected}" = 64
case "$install_expected" in *[!0-9a-f]*) echo 'Invalid installer checksum' >&2; exit 1 ;; esac
if test "$(uname -s)" = Linux; then
  install_actual="$(sha256sum "$install_stage/install-host.sh")"
else
  install_actual="$(shasum -a 256 "$install_stage/install-host.sh")"
fi
if test "${install_actual%% *}" != "$install_expected"; then echo 'Installer checksum does not match' >&2; exit 1; fi
install_phase=''
if test "${install_update:-0}" = 1; then
  bash "$install_stage/install-host.sh" --update --version "$install_version" "$@"
else
  # Once the installer runs, a failure may already have published files or a service.
  # Keep this distinct from the checksum failures above so controllers never reinstall blindly.
  bash "$install_stage/install-host.sh" --version "$install_version" "$@" || exit 73
fi
