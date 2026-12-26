class Gouri < Formula
  desc "Standalone Pure Go (Zero-Cgo) desktop runtime for native WebView apps"
  homepage "https://github.com/choism4/gouri"
  url "https://github.com/choism4/gouri/archive/refs/tags/v0.6.0.tar.gz"
  sha256 "c6791e0ba738d7360290e3089d0489599040bdded8f42083f18738ad2a25bd26"
  license "MIT"
  head "https://github.com/choism4/gouri.git", branch: "main"

  depends_on "go" => :build

  def install
    ENV["CGO_ENABLED"] = "0"
    system "go", "build", *std_go_args(ldflags: "-s -w"), "./cmd/gouri"
  end

  test do
    assert_match "gouri ", shell_output("#{bin}/gouri version")
  end
end
