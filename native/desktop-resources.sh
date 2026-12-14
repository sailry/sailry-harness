# The target-specific MyGo directory is assembled from scratch. Preserve a
# previous staging tree outside the resources MyGo copies into the package.
prepare_desktop_resources() {
  previous_resources=
  if [[ -e "$resources" || -L "$resources" ]]; then
    mkdir -p "$package_root/.runtime/package"
    previous_resources=$(mktemp -d "$package_root/.runtime/package/resources.XXXXXXXX")
    mv -- "$resources" "$previous_resources/original"
  fi
}

restore_desktop_resources() {
  if [[ -n "$previous_resources" ]]; then
    rm -rf -- "$resources"
    mv -- "$previous_resources/original" "$resources"
    rmdir "$previous_resources"
  fi
}
