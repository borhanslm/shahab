# Shahab (شهاب)

[فارسی](README_FA.md)

A VPN panel for selling and managing configs, built on Xray-core and the classic VPN
daemons, with its own encrypted tunnel between servers.

> Under active development. The tunnel manager and the one-click config builder are not
> finished yet, and there is no release to install until the first one is published here.

## What it does

- **Protocols**: VLESS / REALITY, VMess, Trojan, Shadowsocks, Hysteria2, TUIC, NaiveProxy,
  AnyTLS, WireGuard, AmneziaWG, OpenVPN, OpenConnect, L2TP, PPTP, SSTP, IKEv2, GRE, SSH
  and MTProto.
- **No disconnects on edits**: adding, disabling or changing a user, an inbound or a routing
  rule is applied to the running core, so everybody else stays connected.
- **Shahab tunnel engine** (`shahab/`, `cmd/shahab/`): TCP and UDP between two servers, direct
  or reverse, encrypted, over several paths with automatic failover.
- **Several servers, resellers, subscriptions, client groups, a Telegram shop**, monitoring
  and webhooks.

## Install

Once the first release is out:

```bash
curl -fsSL https://raw.githubusercontent.com/borhanslm/shahab/main/install.sh | sudo bash
```

## Build

```bash
git clone --recurse-submodules https://github.com/borhanslm/shahab.git && cd shahab
./build.sh
```

## Credits and license

Licensed under the [GNU GPL v3](LICENSE). Shahab is a modified version of
[UniQue](https://github.com/Miladizadpanah/UniQue), which builds on
[vpn-ui](https://github.com/Sir-MmD/vpn-ui) and
[3x-ui](https://github.com/MHSanaei/3x-ui). Thanks to their authors.
