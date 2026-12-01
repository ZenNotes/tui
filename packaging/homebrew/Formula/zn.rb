class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.20.1/zn_0.20.1_darwin_arm64.tar.gz"
      sha256 "86a5baf9e1f478716a70d1e1f286e9c3092fe50ac5766693db0c42972b920ada"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.20.1/zn_0.20.1_darwin_amd64.tar.gz"
      sha256 "d7f6cb62297d26f79009fc90d6b78c96c42afede11f9d9381af2e477788628d7"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.20.1/zn_0.20.1_linux_arm64.tar.gz"
      sha256 "15c9888e69d54a558a70a12eaaa67909b05fec724ccd8afa8382b7b24c5afc99"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.20.1/zn_0.20.1_linux_amd64.tar.gz"
      sha256 "b692eee9d8caf215cfbffda1d40828287c675896f30d5eb92a772076e7499981"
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
