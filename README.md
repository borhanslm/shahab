# Shahab (شهاب)

[فارسی](README_FA.md)

A VPN panel for selling and managing configs, built on Xray-core and the classic VPN
daemons, with its own encrypted tunnel between servers.

## What it does

- **One button for every config**: VLESS REALITY (TCP, XHTTP, gRPC), Hysteria2, TUIC,
  Trojan, Shadowsocks 2022 and VMess, with the Iran server's address already inside.
- **Tunnels between servers**, set up from the panel over SSH: the Shahab engine (encrypted,
  several paths), GRE, IPIP, SIT, FOU and FRP. Every method is measured, the fastest one is
  used, and the next takes over when it fails.
- **A shop website** of your own: plans and prices, card-to-card payment with a receipt you
  approve, automatic delivery and renewal. Name, colours, texts, pictures, sections and CSS
  are yours to change, with a live preview.
- **No disconnects on edits**: adding, disabling or changing a user, an inbound or a routing
  rule is applied to the running core, so everybody else stays connected.
- **Also**: OpenVPN, OpenConnect, L2TP, PPTP, SSTP, IKEv2, WireGuard, AmneziaWG, SSH, GRE,
  MTProto, NaiveProxy and AnyTLS; several servers, resellers, subscriptions, a Telegram bot
  and shop, monitoring and webhooks.
- **Restores backups** of UniQue and 3x-ui, and gets certificates for your domain.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/borhanslm/shahab/main/install.sh | sudo bash
```

Then `shahab` opens the management menu on the server.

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
