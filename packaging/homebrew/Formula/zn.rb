class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.1/zn_0.25.1_darwin_arm64.tar.gz"
      sha256 "4ba0e0bb97fbae7d23c552c1e99f1051896612d77235151d2b41a1bb752614c9"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.1/zn_0.25.1_darwin_amd64.tar.gz"
      sha256 "e7b8b547e43c901caca6bd7875b606061b023b9d0e5a9d86580ed07add72112c"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.1/zn_0.25.1_linux_arm64.tar.gz"
      sha256 "2fa0eeaeb371462c65d4b27c31e13a3ab49288533047f9e19fb67febbfebc051"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.25.1/zn_0.25.1_linux_amd64.tar.gz"
      sha256 "299e5d9a5ac60a09504830bb58a1a12a6fcae14ffb2988c52c73c519729d638b"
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
