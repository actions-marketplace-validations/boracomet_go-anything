#!/bin/sh
# Prints Formula/go-anything.rb for the Homebrew tap boracomet/homebrew-tap: the macOS and Linux
# archives of the GitHub release of <version>, with the checksums SHA256SUMS of that release lists.
#
#   scripts/homebrew-formula.sh 0.2.0 SHA256SUMS > Formula/go-anything.rb
#
# The workflow go-anything.yml of boracomet/homebrew-tap takes this script from the latest release's
# tag and runs it every hour.
set -eu

[ $# -eq 2 ] || { echo "usage: $0 <version> <SHA256SUMS>" >&2; exit 2; }

version=${1#v}
sums=$2
base="https://github.com/boracomet/go-anything/releases/download/v$version"

sha() {
  file="go-anything-v$version-$1.tar.gz"
  hash=$(awk -v f="$file" '$2 == f || $2 == "*" f { print $1 }' "$sums")
  [ -n "$hash" ] || { echo "no sha256 for $file in $sums" >&2; exit 1; }
  echo "$hash"
}

mac_arm=$(sha darwin-arm64)
mac_x64=$(sha darwin-x64)
linux_arm=$(sha linux-arm64)
linux_x64=$(sha linux-x64)

cat <<RUBY
class GoAnything < Formula
  desc "Migrate apps to Go one piece at a time, checked against recorded behavior"
  homepage "https://github.com/boracomet/go-anything"
  version "$version"
  license "MIT"

  on_macos do
    on_arm do
      url "$base/go-anything-v$version-darwin-arm64.tar.gz"
      sha256 "$mac_arm"
    end
    on_intel do
      url "$base/go-anything-v$version-darwin-x64.tar.gz"
      sha256 "$mac_x64"
    end
  end

  on_linux do
    on_arm do
      url "$base/go-anything-v$version-linux-arm64.tar.gz"
      sha256 "$linux_arm"
    end
    on_intel do
      url "$base/go-anything-v$version-linux-x64.tar.gz"
      sha256 "$linux_x64"
    end
  end

  def install
    bin.install "go-anything"
  end

  test do
    assert_equal "go-anything #{version}", shell_output("#{bin}/go-anything --version").strip
  end
end
RUBY
