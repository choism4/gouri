class Gouri < Formula
  desc "Standalone Pure Go (Zero-Cgo) desktop runtime for native WebView apps"
  homepage "https://github.com/choism4/gouri"
  url "https://github.com/choism4/gouri/archive/refs/tags/v0.12.0.tar.gz"
  sha256 "b24834f6fe8c6edef6a99bb670c073296fdf5e9b28bf73b7e028d6188d8a0f6e"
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
