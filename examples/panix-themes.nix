{
  themes.ember = {
    mode = "dark";
    header.title.fg = "#ebbcba";
    status = {
      ok.fg = "#98c379";
      failed = {
        fg = "#e06c75";
        bold = true;
      };
    };
    phase_status.running = [
      "#31748f"
      "#9ccfd8"
    ];
    spinner = {
      frames = [
        "|"
        "/"
        "-"
        "\\"
      ];
      interval = "120ms";
    };
    border = {
      table = "double";
      overlay = "rounded";
    };
    chars.phase_arrow = ">";
  };
}
