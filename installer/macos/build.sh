#!/bin/sh
# Builds one Mac installer that puts Joltrin in ~/.joltrin/bin and adds it to
# every AI app it finds. No admin password: it installs for one person.
#
#   installer/macos/build.sh VERSION AMD64_BINARY ARM64_BINARY OUTPUT.pkg
#
# JOLTRIN_SIGN_APP and JOLTRIN_SIGN_PKG are the "Developer ID Application" and
# "Developer ID Installer" identities. Without them the installer is not signed
# and macOS refuses to open it from a download, so do not publish that one.
set -eu
[ $# = 4 ] || { sed -n 2,6p "$0" >&2; exit 2; }
version=${1#v} amd64=$2 arm64=$3 out=$4
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

bin="$work/root/.joltrin/bin/sop-mcp-server"
mkdir -p "$(dirname "$bin")"
lipo -create "$amd64" "$arm64" -output "$bin"
chmod 755 "$bin"
if [ -n "${JOLTRIN_SIGN_APP:-}" ]; then
  codesign --force --timestamp --options runtime --sign "$JOLTRIN_SIGN_APP" "$bin"
else
  codesign --force --sign - "$bin" # Apple silicon runs nothing without at least this
fi

COPYFILE_DISABLE=1 pkgbuild --quiet --root "$work/root" --scripts "$here/scripts" --install-location / \
  --identifier com.joltrinhq.mcp --version "$version" "$work/joltrin.pkg"
cat > "$work/distribution.xml" <<XML
<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
  <title>Joltrin</title>
  <domains enable_anywhere="false" enable_currentUserHome="true" enable_localSystem="false"/>
  <options customize="never" require-scripts="false" hostArchitectures="arm64,x86_64"/>
  <conclusion file="done.txt" mime-type="text/plain"/>
  <choices-outline><line choice="joltrin"/></choices-outline>
  <choice id="joltrin" title="Joltrin"><pkg-ref id="com.joltrinhq.mcp"/></choice>
  <pkg-ref id="com.joltrinhq.mcp" version="$version">joltrin.pkg</pkg-ref>
</installer-gui-script>
XML
mkdir "$work/text"
cp "$here/done.txt" "$work/text/"
if [ -n "${JOLTRIN_SIGN_PKG:-}" ]; then
  productbuild --quiet --timestamp --sign "$JOLTRIN_SIGN_PKG" --distribution "$work/distribution.xml" --package-path "$work" --resources "$work/text" "$out"
else
  productbuild --quiet --distribution "$work/distribution.xml" --package-path "$work" --resources "$work/text" "$out"
  echo "not signed: for testing only" >&2
fi
echo "$out"
