class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.0/zn_0.23.0_darwin_arm64.tar.gz"
      sha256 "1e7a28f2fc84e8e3503728fe4a2b6ddc9a1f0f1a506b187d34858ee28e319e18"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.0/zn_0.23.0_darwin_amd64.tar.gz"
      sha256 "8f4d934451a7bcba8b6a81b618f2e2ad24ab6626bca84a07d4193baef0c4f1c8"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.0/zn_0.23.0_linux_arm64.tar.gz"
      sha256 "1c11e124e845b7b0df48df3e609d1967812d0446dd2193d8e7cee04ac98cf407"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.0/zn_0.23.0_linux_amd64.tar.gz"
      sha256 "f2e6bb846512b2884b0e1a1c10fd209b3a34ea32100460498b6d49bfeaf3de87"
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
