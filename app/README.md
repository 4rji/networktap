# <img src="build/appicon.png" width="56" align="center" alt=""> WireLens Network TAP for Mac

The [`wirelens`](../scripts/wirelens) dashboard as a desktop app. It runs on your Mac and controls the WireLens server over SSH.

![Dashboard with live traffic, services and captures](screenshots/dashboard.png)

Nothing is installed on the server. It needs what the [installation](../README.md#quick-install) already sets up: SSH, and a user that can use `sudo` (or `root`).

## Build

On the Mac, install [Go](https://go.dev/dl/) 1.26 or later and the Xcode command line tools (`xcode-select --install`). Then:

```bash
git clone https://github.com/4rji/networktap.git
cd networktap/app
./build.sh install
```

The script checks the requirements, builds the app for Apple silicon and Intel, and copies it to `/Applications`, replacing the previous version. Without `install`, it only leaves it in `build/bin`. The app needs macOS 13 or later.

To change the icon, replace `build/appicon.png` (1024 × 1024) and build again.

The first time it connects, macOS asks for access to the local network. If you refuse, the server looks unreachable: allow it in System Settings > Privacy & Security > Local Network.

## Connect

<img src="screenshots/login.png" width="620" alt="Connection form">

- **Server** can be an address or a name from `~/.ssh/config`. The user, port and keys are taken from there if you leave them empty. `ProxyJump` and `ProxyCommand` are not supported yet.
- **SSH keys** uses the SSH agent and your usual keys, like `ssh` does.
- **Sudo password** is only needed if `sudo` asks for one. With **Password**, the same one is tried.
- The first connection shows the key of the server and asks before trusting it. It is saved in `~/.ssh/known_hosts`. If that key changes later, the app refuses to connect.

Passwords stay in memory until you disconnect or quit. The rest of the form is saved in `~/Library/Application Support/WireLens/settings.json`.

## Use

The keys are the same as in the terminal:

| Key | Action |
|---|---|
| `1` | Turn recording to disk on or off |
| `2` | Turn the local copy (`mon0`) on or off. Turning it off also stops recording |
| `3` | Turn the physical port (`enp4s0`) on or off |
| `4` | Turn automatic cleanup on or off |
| `a` | Start all: start recording and turn on `mon0`, the physical port and automatic cleanup |
| `x` | Archive: stop recording, turn off `mon0` and move all captures to a dated folder |
| `c` | List captures, download one to the Mac, or show commands for it |
| `f` | Instructions for recording on the computer connected to port 4 |
| `h` | Show traffic commands |
| `t` | Choose the refresh time |
| `r` | Refresh now |
| `q` | Close a dialog |

![List of captures with download buttons](screenshots/captures.png)

**Commands** and **Record on PC** open in English. The **English / Español** buttons change the language, and the app remembers it.

The scale of the charts follows the traffic: its top adapts to the highest rate on screen (1, 2, 5, 10, 20, 50… Mbps) and is the same for all the interfaces, so you can compare them. Move the pointer over them to read a value. If the connection drops, the app connects again by itself.

> Captures can contain passwords. Downloaded files are readable only by you.

## How It Works

| Folder | Content |
|---|---|
| `internal/wirelens` | Reads the state and changes the services. No interface and no SSH, so a terminal version in Go could use it too |
| `internal/remote` | SSH: login, `known_hosts`, `sudo` and downloads |
| `app.go` | The methods that the page can call |
| `frontend/src` | The page, in plain HTML, CSS and JavaScript |
| `lab` | A disposable server in Docker, for the tests |

The app opens one root shell per connection and sends the commands through it. `sudo` authenticates once, instead of on every refresh.

`internal/wirelens` repeats the logic of `scripts/wirelens`. When you change one, change the other. The tests in `lab` run every action with both versions and compare the result:

```bash
go test ./internal/...
./lab/up.sh
WIRELENS_LAB=127.0.0.1:2222 go test ./lab
docker rm -f wirelens-lab-2222
```

To develop on Linux, install `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`, and run `go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.6 build -tags webkit2_41`. The screenshots were taken there, connected to the lab.
