# Dunhand

> Developer preview. Final wording to come.

Dunhand lets Claude use **your own Chrome** — the profiles you are already signed in to — and run commands on
**your Mac**, while you stay in charge. Claude can read pages freely. Before it clicks, types, opens a new site or
runs a command, Dunhand shows a native macOS dialog with the exact action in plain words:
**Allow once**, **Always allow on this site / for this folder**, or **Deny**. Requests too long to show in full are
refused rather than cut short.

macOS only · Google Chrome only · unsigned developer preview · MIT licensed.

## What it does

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

## Install

You need macOS, Google Chrome, and either Go 1.24+ (to build from source) or a release build.

1. Get the code and install the app and Chrome connection:
   ```sh
   git clone <this repository> dunhand && cd dunhand
   ./scripts/build.sh      # builds dist/dunhand and dist/dunhand.mcpb (needs Go; Node optional)
   ./scripts/install.sh    # installs ~/.dunhand/bin/dunhand and Chrome's native-messaging host file
   ```
2. **Chrome:** open `chrome://extensions`, turn on **Developer mode**, click **Load unpacked**, and choose the
   `extension` folder. The extension id must be `ihphajbkolhigclhmamkeefkdmkhbleb`. Repeat in each Chrome profile
   you want Dunhand to use.
3. **Claude Desktop:** double-click `dist/dunhand.mcpb` and click **Install**.
   **Claude Code / Cowork:** add this repository as a plugin (it has `.claude-plugin/plugin.json` and `.mcp.json`;
   the plugin starts the binary that `install.sh` put in `~/.dunhand/bin`).
4. **Test:** ask Claude *"Use Dunhand to open https://example.com and list the links on the page."* Approve the dialog.

To remove it: `./scripts/uninstall.sh` (add `--all` to also delete settings and the activity log), then remove the
extension from Chrome and from Claude.

## Stay in control

- `~/.dunhand/bin/dunhand stop` — kill switch: cancels the running action and makes every tool refuse.
- `~/.dunhand/bin/dunhand resume` — turn it back on.
- `~/.dunhand/bin/dunhand status` — show allowed sites, folders and whether whole-screen captures are allowed.
- `~/.dunhand/bin/dunhand forget` — remove every "Always allow".

Settings, allowances and the activity log live in `~/Library/Application Support/Dunhand/` (readable only by you).

## Data

Dunhand makes **no network calls of its own** and has no telemetry. Page content, screenshots and command output
go only to the Claude app that called the tool, as the tool's result. Everything else stays on your Mac.

## Security

See [SECURITY.md](SECURITY.md) for the threat model, the known limits and how to report a problem.

## License

MIT © 2026 Nouman Sadiq. See [LICENSE](LICENSE).
