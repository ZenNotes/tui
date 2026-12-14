class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.22.0/zn_0.22.0_darwin_arm64.tar.gz"
      sha256 "761f594393cfd7b67d935e208f67a3c47808ed1e21609dc199d529f409467ed9"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.22.0/zn_0.22.0_darwin_amd64.tar.gz"
      sha256 "a575694315ef97962bc16fe9e9ba05730afb7bdf611053dbbcd5478080ed1b09"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.22.0/zn_0.22.0_linux_arm64.tar.gz"
      sha256 "b9401aa7b63aab1e15f99b73c9cf67b81e046357ea328dd4ca25dd46e2e68b7c"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.22.0/zn_0.22.0_linux_amd64.tar.gz"
      sha256 "3c403b2852976468a430e68d45bff83444a8c63db92edcef1af8e8a0996f9967"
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
