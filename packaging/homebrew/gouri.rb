class Gouri < Formula
  desc "Standalone Pure Go (Zero-Cgo) desktop runtime for native WebView apps"
  homepage "https://github.com/choism4/gouri"
  url "https://github.com/choism4/gouri/archive/refs/tags/v0.13.2.tar.gz"
  sha256 "fd445d0adc054907c52bd3cd2cec75672fe15892e0d1d961c9035077c95a17b5"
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
