# Dunhand

**Ask your AI. Dunhand gets it done.**

Dunhand is a free helper app for your Mac that plugs into Claude Desktop. You tell Claude what you want done on your computer. Dunhand does the whole job on your machine — in your own signed-in Chrome in a background tab, plus the terminal, files, screenshots and scheduled jobs — and hands back one short line: done, or what went wrong. It never takes over your screen, so you keep working. And because it doesn't take a screenshot at every step the way screen-driving "computer use" does, it uses a fraction of the usage.

> **Developer preview.** Mac only, Claude Desktop only. It works, it's early, and some jobs will trip. Please open an issue when one does. Windows and ChatGPT desktop are next.

## Install

Dunhand needs a Mac and Google Chrome. Pick one route.

### Route A: the easy way (no coding)

1. Download **`Dunhand-0.1.0-mac.zip`** from the [latest release](https://github.com/noumanbinsadiq/dunhand/releases/latest) and double-click it to unzip.
2. Open the unzipped `Dunhand-0.1.0` folder. **Right-click "Install Dunhand.command" and choose Open**, then click Open again. (macOS warns you because this early preview isn't signed by Apple. Right-click, then Open is the way past it.) A Terminal window installs Dunhand and tells you when it's done; press Enter to close it.
3. In Chrome, go to `chrome://extensions`, turn on **Developer mode** (top right), click **Load unpacked** and choose the `extension` folder from the same download. The extension id should read `ihphajbkolhigclhmamkeefkdmkhbleb`. Do this in each Chrome profile you want Dunhand to use.
4. Double-click **`dunhand.mcpb`**, then press **Install** in Claude Desktop.
5. Try it. Ask Claude: *"Use Dunhand to open https://example.com and list the links."* Approve the box that appears.

### Route B: from source

You need Go 1.24 or newer. Node is optional (it only validates the `.mcpb` bundle).

```sh
git clone https://github.com/noumanbinsadiq/dunhand.git && cd dunhand
./scripts/build.sh      # builds dist/dunhand and dist/dunhand.mcpb
./scripts/install.sh    # installs ~/.dunhand/bin/dunhand and Chrome's native-messaging host file
```

Then do steps 3 to 5 above, using `dist/dunhand.mcpb`. For Claude Code or Cowork, add this repository as a plugin instead (it has `.claude-plugin/plugin.json` and `.mcp.json`).

### Uninstall

Double-click **"Uninstall Dunhand.command"** (or run `./scripts/uninstall.sh`; add `--all` to also delete settings and the activity log). Then remove the Dunhand extension in `chrome://extensions` and the Dunhand extension in Claude Desktop.

## What it can do

| Tool | What it does | Asks you first? |
|---|---|---|
| `browser_read` | Lists a page's buttons, links and fields as short lines with refs (`e12 button "Save"`) | Only to open a site for the first time |
| `browser_act` | Runs a batch of steps: open, nav, back, click, type, select, check, scroll, key, wait, text, load, sleep | Yes, for anything that changes a page or opens a new site |
| `browser_tabs` | Lists connected Chrome profiles and the tabs in the "Dunhand" tab group | No |
| `screenshot` | Screenshot of the Dunhand tab or the whole screen, downscaled | Only for the whole screen |
| `run_command` | Runs a shell command (`/bin/zsh -lc`) in a folder, with a timeout and output cap | Yes |
| `activity_log` | Shows the last actions Dunhand took or refused | No |

Dunhand works only in tabs inside a collapsed **Dunhand** tab group that opens in the background; it never
touches your other tabs and never takes focus.

Dunhand works only in tabs inside a collapsed **Dunhand** tab group that opens in the background; it never touches your other tabs and never takes focus.

## What you can ask

- "Download all my invoices from my email this month into one folder."
- "Fill this form from that spreadsheet, one row at a time."
- "Check my website is up every morning at 8 and tell me if it isn't."
- "Run the tests. If they pass, push the branch."

## Safety model

- **Reading is free.** Dunhand can look, list, open and read without asking.
- **Changing asks first.** Before it sends, submits, deletes, moves, buys or otherwise changes anything, it asks you.
- **Stop button.** Ends the current job.
- **Activity log.** Every step, in order, on your Mac.
- **No data collected, ever.** Dunhand sends nothing to us. Your AI app sees what each job needs, under that app's own terms.
- **Runs locally.** It uses the Chrome you're already signed into; it doesn't need your passwords.

## Stay in control

- `~/.dunhand/bin/dunhand stop` — kill switch: cancels the running action and makes every tool refuse.
- `~/.dunhand/bin/dunhand resume` — turn it back on.
- `~/.dunhand/bin/dunhand status` — show allowed sites, folders and whether whole-screen captures are allowed.
- `~/.dunhand/bin/dunhand forget` — remove every "Always allow".

Settings, allowances and the activity log live in `~/Library/Application Support/Dunhand/` (readable only by you).

See [SECURITY.md](SECURITY.md) for the threat model, known limits and how to report a problem.

## Free, no strings

The core is free forever. Paid extras (ready-made jobs, helpers, team features) may come later, on top. The free core won't shrink.

## License

MIT. Provided as-is, with no warranty of any kind. See `LICENSE`.

## Links

- Code and releases: https://github.com/noumanbinsadiq/dunhand
- Website: https://dunhand.com

## Made by

Made by [Nouman Sadiq](https://noumansadiq.com).
