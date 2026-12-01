from: 2026-12-01-work-board

Render card files as markdown in the board's preview pane: a coop view subcommand renders with glamour (same Charm family as bubbletea/lipgloss) at the pane width and pipes into less -R -c, with plain less then cat as fallbacks — plain less shows raw markdown, and no external renderer (glow, mdcat, bat) can be assumed installed
