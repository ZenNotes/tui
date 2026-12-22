class Zn < Formula
  desc "ZenNotes command-line interface and terminal app for Markdown notes"
  homepage "https://github.com/ZenNotes/tui"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.1/zn_0.23.1_darwin_arm64.tar.gz"
      sha256 "c1421386389832d956cbd71526bcaca7ff766bb9f70e3f7b8d80bf3a3c4c8627"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.1/zn_0.23.1_darwin_amd64.tar.gz"
      sha256 "d8781aca2004af310dcc4aadddff7ff489c58b5783e644e5645ca654e7207280"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.1/zn_0.23.1_linux_arm64.tar.gz"
      sha256 "2145e0a95b4c8cbc6dd95267efd07fcee36f6c44a725c16418b36a7ba9822c6f"
    end
    on_intel do
      url "https://github.com/ZenNotes/tui/releases/download/v0.23.1/zn_0.23.1_linux_amd64.tar.gz"
      sha256 "24a90ee756a0a316b6faae25de9d173a1fc223b167850b07428427f3932b7722"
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
