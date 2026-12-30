class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.2/zn_0.25.2_darwin_arm64.tar.gz"
      sha256 "3f939111205340f93bdf455436f0add3276ee110e546e1e8d12f9e8e85e390f4"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.2/zn_0.25.2_darwin_amd64.tar.gz"
      sha256 "60301097009b16442584126d2ef7bde930b4fe4273e07fde5e5df7d8ca330600"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.2/zn_0.25.2_linux_arm64.tar.gz"
      sha256 "29e1b3c3d63ffbc8d9ee509b05a4e0b44e08840a9c4ceaea7fb10299b804ef9e"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.2/zn_0.25.2_linux_amd64.tar.gz"
      sha256 "6b338a6d5d3edebc1fd8331b012301a095e673a5f92856fc3e642afd31bca939"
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
