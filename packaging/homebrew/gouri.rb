class Gouri < Formula
  desc "Standalone Pure Go (Zero-Cgo) desktop runtime for native WebView apps"
  homepage "https://github.com/choism4/gouri"
  url "https://github.com/choism4/gouri/archive/refs/tags/v0.8.0.tar.gz"
  sha256 "e0408a0f8222ebcd4b8644517b25aeaba3df7734bb5e9b08f266efd8cebb5328"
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
