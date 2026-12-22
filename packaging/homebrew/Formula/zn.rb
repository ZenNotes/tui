class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.24.0/zn_0.24.0_darwin_arm64.tar.gz"
      sha256 "298bdecf3ee4e791ebc3eb7353aecad4ab1fe93a90d86ae7b2cd195b0b2a5c27"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.24.0/zn_0.24.0_darwin_amd64.tar.gz"
      sha256 "a223f6d23acc170c86d1e9fed5c911800b48955f3c0eea27fd097b371843b51d"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.24.0/zn_0.24.0_linux_arm64.tar.gz"
      sha256 "dcc0073519d8320ad778c881b3fb1c214f43c17993ff74d4190867f6b9947b58"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.24.0/zn_0.24.0_linux_amd64.tar.gz"
      sha256 "8422d93bcb70e0008c033e4cc9959535d829b5e9fdba043ee092a178632a47ac"
    end
  end

  def install
    bin.install "zn"
  end

  def caveats
    <<~EOS
      zn renders display math with typst by default. To draw LaTeX math instead
      (math = "latex" under [terminal] in config.toml), zn runs pdftex and
      pdftocairo installed on your computer; it does not include TeX. On macOS:
        brew install --cask basictex
        brew install poppler
        sudo tlmgr install standalone varwidth preview xcolor amsmath amsfonts mhchem pgf
      On Linux, install your distribution's TeX Live and poppler packages.
      Run zn doctor to check; it prints the commands for your system.
    EOS
  end

  test do
    ENV["ZENNOTES_CONFIG_DIR"] = (testpath/"config").to_s
    assert_match version.to_s, shell_output("#{bin}/zn --version")

    system bin/"zn", "init", testpath/"notes"
    (testpath/"notes/Homebrew.md").write("# Homebrew\n\nA note from the formula test.\n")
    assert_equal "# Homebrew\n\nA note from the formula test.\n",
                 shell_output("#{bin}/zn read Homebrew.md --vault #{testpath}/notes")
  end
end
