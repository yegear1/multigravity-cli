# Test Environment & Blind Vault Setup (`multigravity-e2e`)

## 1. Dedicated QA Profile Home (Layer B)

Keep live E2E accounts strictly isolated from real user profiles (`~/AntigravityProfiles` / `%USERPROFILE%\AntigravityProfiles`):

- **Linux:** `$HOME/AntigravityProfiles-E2E`
- **Windows:** `%USERPROFILE%\AntigravityProfiles-E2E`

### One-Time Profile Creation

**Linux (Bash):**
```bash
export MULTIGRAVITY_HOME="$HOME/AntigravityProfiles-E2E"
mkdir -p "$MULTIGRAVITY_HOME"
chmod 700 "$MULTIGRAVITY_HOME"

./bin/multigravity new e2e-a --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#0ea5e9"
./bin/multigravity new e2e-b --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#10b981"
./bin/multigravity new e2e-unauth --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#ef4444"
```

**Windows (PowerShell):**
```powershell
$env:MULTIGRAVITY_HOME = Join-Path $env:USERPROFILE "AntigravityProfiles-E2E"
New-Item -ItemType Directory -Force -Path $env:MULTIGRAVITY_HOME | Out-Null

.\bin\multigravity.exe new e2e-a --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#0ea5e9"
.\bin\multigravity.exe new e2e-b --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#10b981"
.\bin\multigravity.exe new e2e-unauth --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#ef4444"
```

> Leave `e2e-unauth` **permanently logged out**. It is required to validate the HTTP `401 profile_unauthenticated` invariant.

---

## 2. Blind Vault Contract (Zero Secret Exposure to Agents)

1. **Primary credential source:** Each profile's own isolated file vault (`<QA_HOME>/<profile>/.gemini/antigravity-cli/antigravity-oauth-token` and `<QA_HOME>/<profile>/.gemini/jetski-standalone-oauth-token`, mode `0600`), written by `multigravity login <profile>` with `GEMINI_FORCE_FILE_STORAGE=true`.
   - Never touch the host OS keyring entry `gemini:antigravity`.
2. **Optional external blind vault (for login fallback metadata):**
   - Point `MULTIGRAVITY_E2E_VAULT_DIR` (or `MULTIGRAVITY_E2E_VAULT_FILE`) to a directory/file **strictly outside the repository** (e.g., `~/.config/multigravity-e2e/vault` with `chmod 700` on Linux, or `%LOCALAPPDATA%\multigravity-e2e\vault` restricted to the current Windows user via `icacls`).
   - Optionally point `MULTIGRAVITY_E2E_LOGIN_HELPER` to a local script that consumes that vault blindly (zero stdout/stderr printing of emails/passwords/tokens) and never writes secrets to repo files or logs.
   - The `vault-check` script ONLY reports one of 3 opaque status codes:
     - `AUTHENTICATED` — `multigravity login status <profile> --json` returned `authenticated: true`.
     - `VAULT_PRESENT_NEEDS_LOGIN` — profile is not authenticated, but a blind vault entry exists for `<profile>`.
     - `NEEDS_HUMAN_LOGIN` — neither a valid profile token nor a blind vault entry exists.
3. **Interactive OAuth2 PKCE / CAPTCHA rule:**
   - Google OAuth2 PKCE (`multigravity login`) may require interactive browser consent, 2FA, or anti-bot/CAPTCHA checks.
   - Agents MUST NOT attempt to solve or bypass CAPTCHAs/MFA. When `vault-check` returns `VAULT_PRESENT_NEEDS_LOGIN` without a non-interactive helper or `NEEDS_HUMAN_LOGIN`, pause Layer B and ask the human to run:
     - Linux: `MULTIGRAVITY_HOME="$HOME/AntigravityProfiles-E2E" ./bin/multigravity login e2e-a` (and `e2e-b`)
     - Windows: `$env:MULTIGRAVITY_HOME="$env:USERPROFILE\AntigravityProfiles-E2E"; .\bin\multigravity.exe login e2e-a` (and `e2e-b`)
   - Use `--no-browser` if running in a headless/remote shell.

---

## 3. Tool Prerequisites

| Tool | Linux | Windows | Required For |
| :--- | :--- | :--- | :--- |
| `multigravity` binary | `./bin/multigravity` | `.\bin\multigravity.exe` | Layers A, B, C |
| `git` | Required | Required | Sandbox repo + `check-tauri-diff` |
| `bash` / `pwsh` | Bash 4+ | PowerShell 5.1+ / 7+ | Helper scripts |
| `python3` or `jq` | Recommended | Recommended (or `ConvertFrom-Json`) | JSON assertions |
| `pnpm` | Required for A6/C | Required for A6/C | Desktop Vite dev server / Tauri |
| `agent-browser` | Required for A6 | Required for A6 | Headless browser QA with `--session` |
| `agy` | Optional (Layer B) | Optional (Layer B) | Real `headless` / `exec` / `dispatch` |
| `go` | Optional (rebuild only) | Optional (rebuild only) | Rebuilding binary / `go test` |
| `cargo` + `rustc` | Layer C only | Layer C only | Compiling/running native Tauri |
| `xvfb-run` + `tauri-driver` / `webkit2gtk-driver` | Layer C only (headless Linux) | N/A (use desktop session) | Automated native Tauri UI checks |
