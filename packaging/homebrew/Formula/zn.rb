class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.21.0/zn_0.21.0_darwin_arm64.tar.gz"
      sha256 "e487a8cda2a51adfc0dbdf339574a26b1f28433232920fbf318d4c0b23d3ba94"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.21.0/zn_0.21.0_darwin_amd64.tar.gz"
      sha256 "514f318553394ca95b17a7dc45734fa4d1b0bdb676a7fb1784cdb6eb05c4a2b4"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.21.0/zn_0.21.0_linux_arm64.tar.gz"
      sha256 "8704d12312150c2b393cf9041eab68ceed8b7dcd5e828d051f3f5c58ce3d6cd9"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.21.0/zn_0.21.0_linux_amd64.tar.gz"
      sha256 "45c0b67c717daa3cc393290fd48dc6c09f96c4663cfb1bf843455219cc448a15"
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
