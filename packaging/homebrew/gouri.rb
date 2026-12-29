class Gouri < Formula
  desc "Standalone Pure Go (Zero-Cgo) desktop runtime for native WebView apps"
  homepage "https://github.com/choism4/gouri"
  url "https://github.com/choism4/gouri/archive/refs/tags/v0.9.0.tar.gz"
  sha256 "7cd1edd1ae14981f2f1f61f622b97397e05070253ab19937269c4627e244aae3"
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
