# check-usage in Blood

The server, command line and terminal dashboard, written in [Blood](https://blood-lang.org). It reads and writes the same files as the Go version and speaks the same protocol, so either one can replace the other, and paired devices keep working.

| Folder | What it holds |
| --- | --- |
| `core` | The JSON contract, the client for a paired server, display rows and settings |
| `providers` | Reads limits from each provider |
| `server` | Accounts, devices, native CLIs, the HTTP server and the JSON-RPC interface |
| `cli` | Commands, setup wizard, updater and dashboard |
| `parity` | Compares this program with the Go version |

## Build

Needs Blood 0.0.28 and Clang 16 or newer.

```bash
cd blood
blood check --all-errors
blood test
BLOOD_CPU=generic blood build check_usage.main -o check-usage
```

Without `BLOOD_CPU=generic`, the program only starts on CPUs with AVX2.

## Compare with the Go version

```bash
blood/parity/run.sh
```

This builds both programs and puts them through the same 620 cases: commands, sign-ins, the HTTP server, the setup wizard and the dashboard. It compares what they print, the requests they send and the files they save, and takes about four minutes. It needs Go, Blood and Podman. The providers are fakes inside a container without network access, so no account is touched.

Run it after a change to either version. It fails on any difference that is not in `parity/known-differences.txt`. To run one group or case: `blood/parity/run.sh server "renew claude"`.

## Differences from the Go version

Commands, messages, exit codes, files, the HTTP interface and the dashboard follow the Go version (v22). What differs:

- **Platforms:** Linux on x86-64 and arm64, and Apple silicon Macs. There is no Windows or Intel Mac build, because the TLS library has no archive for them. On Linux the program needs glibc.
- **TLS:** Provider connections and HTTPS to the server need TLS 1.3.
- **Redirects:** Provider requests never follow redirects, and `update` refuses to go from HTTPS to HTTP. The Go version does both.
- **Short terminals:** The Resets tab and the tiles keep the header on screen. The Go version draws more lines than fit and loses it.
- **Selection:** The dashboard keeps the same account selected when a rename changes the order.
- **Antigravity plan:** When `agy` only answers over HTTPS with its own certificate, reading the plan needs `curl`. Usage works without it.
- **Updates:** Releases are still the Go version, so `update` replaces this program with it. That is also the quickest way back.
- **Error texts** from the network and the system are worded differently.

## Security

This is an experiment on a compiler that is itself pre-alpha, so run it as your own user on loopback and let Tailscale Serve provide HTTPS. The server refuses to listen anywhere but on loopback or a Tailscale address.

Do not run it next to the Go server on the same accounts for long. Both lock the files they share, but each renews logins that are about to expire, and some providers accept a renewal token only once.
