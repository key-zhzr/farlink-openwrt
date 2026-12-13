# Farlink Router for OpenWrt

[Farlink OpenWrt](https://github.com/key-zhzr/farlink-openwrt) lets a signed-in Farlink client wake a PC from another network. The router opens an outbound TLS WebSocket to your `farlink-server`. The router needs no public IP, port forwarding or inbound WAN service.

## Before installing

- Use an OpenWrt router with `procd`, a working clock, a trusted CA bundle and HTTPS access to the Farlink server. Allow about 12 MiB of free persistent space for the binary and 16 MiB of temporary space for the installer. An upgrade also needs room for a second copy of the binary until replacement.
- Deploy a `farlink-server` that advertises `router_wol_v1` in `GET /`. A reverse proxy must preserve the original `Host`, forward HTTPS requests under `/api/v1/routers`, and pass WebSocket upgrades at `/router/ws` to the same server process. Set its idle timeout above 90 seconds. The router verifies the server's TLS certificate using the system trust store.
- Connect the PC by Ethernet to the selected LAN. Enable wake by PCIe or LAN in firmware and Wake on Magic Packet in the network adapter settings. On Windows, enable the adapter's permission to wake the computer. If waking works from sleep but fails after shutdown, check Fast Startup, firmware power-saving settings and whether the adapter stays powered.

## Install or upgrade

Run this command as root on the router. It uses the latest stable [GitHub release](https://github.com/key-zhzr/farlink-openwrt/releases), checks the package against `SHA256SUMS.txt`, preserves existing settings, enables startup at boot and prints the local identity and setup URL.

```sh
wget -O /tmp/install-openwrt.sh https://github.com/key-zhzr/farlink-openwrt/releases/latest/download/install-openwrt.sh && sh /tmp/install-openwrt.sh
```

For a specific release, download `install-openwrt.sh` from that release and run `FARLINK_VERSION=v1.0.0 sh /tmp/install-openwrt.sh` with the desired tag. On small routers you can copy an extracted release directory from a computer and run `sh /tmp/farlink-router-linux-arm64/install-openwrt.sh --local /tmp/farlink-router-linux-arm64`. Substitute your architecture. Check the downloaded archive against the release checksum before extracting it.

The installer checks `uname -m` and distinguishes the two MIPS byte orders using `opkg print-architecture`, `apk --print-arch` or the BusyBox ELF header. Set `FARLINK_ARCH` to override detection.

| Release suffix | CPU | Go target |
| --- | --- | --- |
| `amd64` | x86-64 | `linux/amd64` |
| `arm64` | AArch64 | `linux/arm64` |
| `armv7` | ARMv7 | `linux/arm`, `GOARM=7` |
| `mipsle` | MIPS little-endian | `linux/mipsle`, `GOMIPS=softfloat` |
| `mips` | MIPS big-endian | `linux/mips`, `GOMIPS=softfloat` |
| `riscv64` | 64-bit RISC-V | `linux/riscv64` |

## Pair the router

1. On a computer that can reach the router, open an SSH tunnel. Replace `192.168.1.1` with the router's LAN address. Keep the terminal open during setup.

   ```sh
   ssh -N -L 9098:127.0.0.1:9098 root@192.168.1.1
   ```

2. Open [the local status page](http://127.0.0.1:9098/) in a browser. The setup service listens only on loopback. Keep port 9098 private.
3. Generate a pairing code from your signed-in Farlink account. If your client lacks a pairing screen, use the authenticated API shown below. Each code lasts ten minutes, works once, and replaces the account's previous code.
4. Enter the server origin, for example `https://farlink.example:9099`, and the code. Select **Pair router**. Refresh the page to see **Connected**. The page also accepts the current Farlink account access token for direct registration. A code minimizes the amount of account access given to the router.
5. Use **Test wake** next to a LAN record or type the target Ethernet MAC. This works even before pairing. Once the local test works, try the authenticated remote wake from a client outside your LAN.

The local identity persists across reboots. The router saves the identity, server origin, router ID and router-only credential in `/etc/farlink-router/binding.json` with private permissions. Treat this file and configuration backups as sensitive. The pairing code and account access token are discarded. To move to another account, remove the router from the old account and select **Forget local binding** before pairing again. Removing the router from the account revokes the credential and closes its socket.

For platforms where the UCI file survives a system upgrade but `/etc/farlink-router` is outside the backup, add `/etc/farlink-router/binding.json` to `/etc/sysupgrade.conf` before upgrading if you want to keep the pairing. Verify that backups containing this file are protected.

## Configure OpenWrt

The installer writes `/usr/sbin/farlink-router`, `/etc/init.d/farlink-router` and `/etc/config/farlink-router`. The defaults use `br-lan`, the web address `127.0.0.1:9098`, and raw Ethernet plus UDP. Choose the Linux bridge name, including the VLAN suffix where applicable. For example, to use `br-lan.10` and disable raw Ethernet, run the following on the router.

```sh
uci set farlink-router.main.interface='br-lan.10'
uci set farlink-router.main.raw='0'
uci set farlink-router.main.name='Office'
uci set farlink-router.main.server='https://farlink.example:9099'
uci commit farlink-router
/etc/init.d/farlink-router restart
/etc/init.d/farlink-router status
logread -e farlink-router
```

`server` supplies the setup form's default origin. The current binding keeps its original server until you forget it. Set `enabled` to `0` to disable startup or change `listen` to another loopback port and adjust the SSH tunnel.

The daemon reads `/tmp/dhcp.leases`, `/proc/net/arp` and, when available, `ip -4 neigh show dev INTERFACE` every 30 seconds. It filters IPv4 records to the selected LAN, merges by MAC and preserves DHCP hostnames. A lease can refer to a sleeping device. These records cannot reliably identify the operating system. The router uploads the current snapshot on connection and every minute. Account members with a valid session can see the router's LAN IPs, MACs and hostnames. Disconnect or unbind a router to stop new reports. Deleting the binding also deletes the server's stored snapshot.

Every valid wake sends the standard 102-byte magic packet to UDP ports 9 and 7 on the IPv4 subnet broadcast addresses and `255.255.255.255`. Linux binds the socket to the selected interface. With `raw=1` the daemon also tries an Ethernet broadcast frame with EtherType `0x0842`. The default service runs as root for interface binding and raw packet access. A `sent` response counts successful local sends. Verify that the PC actually powers up using Farlink presence or the PC itself.

## Farlink API

Use HTTPS. The examples assume `SERVER` contains the origin and `ACCESS_TOKEN` holds a current account access token in your local shell. Run the commands on your computer. Keep tokens out of shell history and shared logs.

```sh
curl -fsS -X POST -H "Authorization: Bearer $ACCESS_TOKEN" "$SERVER/api/v1/routers/bind-code"
curl -fsS -H "Authorization: Bearer $ACCESS_TOKEN" "$SERVER/api/v1/routers"
curl -fsS -X POST -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"mac":"02:11:22:33:44:55"}' "$SERVER/api/v1/routers/wake"
```

- `POST /api/v1/routers/bind-code` returns HTTP 201 with `code` and `expires_at` in Unix seconds. The router redeems it using `POST /api/v1/routers/bind` with `{code, identity, name, lan_mac}`. Alternatively, `POST /api/v1/routers` accepts the account bearer and `{identity, name, lan_mac}`. Both registration methods return `router_id`, `token` and `ws_url`. Registering the same identity again on that account rotates the router credential.
- `GET /api/v1/routers` returns `routers` with `router_id`, `online`, `last_seen` and `lan_hosts`. Each host contains `mac`, `ip`, `hostname` and `last_seen`.
- `POST /api/v1/routers/wake` selects an online router on your account with a matching MAC. If all online snapshots have aged out that MAC, it sends to every online router on your account and accepts the first success. To restrict the request to one router use `POST /api/v1/routers/{router_id}/wake` with the same body.
- A successful wake returns `request_id`, `router_id`, `mac`, `status: "sent"` and `packets_sent`. Check `400 invalid_mac`, `503 router_offline`, `502 wake_failed` or `504 wake_timeout` when troubleshooting. A timeout leaves delivery uncertain.
- `DELETE /api/v1/routers/{router_id}` revokes the binding and removes its LAN records.

The daemon uses `Authorization: Bearer <router credential>` on `/router/ws`. It verifies `router_connected`, sends `lan_hosts` snapshots, reads `lan_hosts_ack` and responds to each `wol_request` with a `wol_result` carrying the same `request_id`. Ping/pong and reconnect backoff keep the session alive behind NAT.

## Uninstall

```sh
sh /tmp/install-openwrt.sh --uninstall
```

This preserves UCI settings and credentials for reinstallation. Use `--purge` to remove them as well. If the script has disappeared after a reboot, download it again. Revoke the router in the Farlink account separately.

## Build from source

Use a supported Go toolchain (Go 1.23 or newer) and a POSIX shell on a development machine. The standalone binary has no cgo or external runtime dependencies.

```sh
git clone https://github.com/key-zhzr/farlink-openwrt.git
cd farlink-openwrt
go vet ./...
go test -race ./...
scripts/build-openwrt.sh
```

To select targets, run `VERSION=v1.0.0 scripts/build-openwrt.sh arm64 mipsle`. `dist/` contains stripped `farlink-router-linux-ARCH` binaries, `.tar.gz` bundles, `install-openwrt.sh` and `SHA256SUMS.txt`. Each bundle includes the executable, init script, UCI defaults and installer. The release workflow accepts `v*` version tags and manual platform selections. Choose `build_only` to keep results in workflow artifacts or `prerelease` to publish a preview.

For a native `.ipk` or `.apk`, use an OpenWrt SDK matching your device. From the SDK root, link the checkout's `openwrt` directory and build with the packages feed's Go support.

```sh
./scripts/feeds update packages
./scripts/feeds install golang
ln -s /absolute/path/to/farlink-openwrt/openwrt package/farlink-router
make defconfig
make package/farlink-router/compile V=s
```

Install the generated package from `bin/packages/` with your router's package manager. Run `/etc/init.d/farlink-router enable` and `/etc/init.d/farlink-router start`, then follow the SSH pairing instructions. Use the package manager for subsequent removal if you installed this way.
