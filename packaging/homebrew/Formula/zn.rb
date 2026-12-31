class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.3/zn_0.25.3_darwin_arm64.tar.gz"
      sha256 "73080cb7783ee398e6ffc6b2ac48f6e746b63a7a18c406c86f7098090705dbb1"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.3/zn_0.25.3_darwin_amd64.tar.gz"
      sha256 "7b14f83e49032bf894abb03992c3376ad8049b02c4d280b1d564af511ff47411"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.3/zn_0.25.3_linux_arm64.tar.gz"
      sha256 "8a0bc22a3a3ea36da6855a56ccf9b067964fdf44bc57600575167827d5205e13"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.3/zn_0.25.3_linux_amd64.tar.gz"
      sha256 "87dd9fc4351234c592b96b25a167a587967dc0fbd8baaee1101787ca24e18a79"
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
