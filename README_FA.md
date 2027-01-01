# شهاب

[English](README.md)

پنل فروش و مدیریت کانفیگ، بر پایه‌ی Xray-core، با موتور تانل رمزدار اختصاصی بین سرورها.

## چه کارهایی می‌کند

- **ساخت همهٔ کانفیگ‌ها با یک دکمه**: VLESS REALITY (TCP، XHTTP، gRPC)، Hysteria2، TUIC، Trojan، Shadowsocks 2022 و VMess، با آدرس سرور ایران داخلشان.
- **تانل بین سرورها از داخل پنل**: موتور اختصاصی شهاب (رمزدار و چندمسیره)، GRE، IPIP، SIT، FOU و FRP. همه تست می‌شوند، سریع‌ترین استفاده می‌شود و اگر قطع شد بعدی جایش را می‌گیرد.
- **سایت فروش خودت**: بسته و قیمت دلخواه، کارت‌به‌کارت با رسید، تأیید تو، تحویل و تمدید خودکار. اسم، رنگ، متن، عکس، بخش‌ها و CSS را خودت عوض می‌کنی و همان لحظه پیش‌نمایشش را می‌بینی.
- **بدون قطعی هنگام ویرایش**: عوض‌کردن کاربر، اینباند یا روتینگ، بقیه را قطع نمی‌کند.
- **بقیه**: OpenVPN، OpenConnect، L2TP، PPTP، SSTP، IKEv2، WireGuard، AmneziaWG، SSH، MTProto، چند سرور، فروشنده، سابسکریپشن، ربات و فروشگاه تلگرام.
- **بکاپ UniQue و 3x-ui** را برمی‌گرداند و برای دامنه‌ات SSL می‌گیرد.

## نصب

```bash
curl -fsSL https://raw.githubusercontent.com/borhanslm/shahab/main/install.sh | sudo bash
```

بعد از نصب، دستور `shahab` روی سرور منوی مدیریت را باز می‌کند.

## حذف

```bash
sudo /opt/shahab/shahab-amd64 --uninstall
```

## ساختن از روی کد

```bash
git clone --recurse-submodules https://github.com/borhanslm/shahab.git && cd shahab
./build.sh
```

## مجوز

[GPL v3](LICENSE). شهاب نسخه‌ی تغییریافته‌ی [UniQue](https://github.com/Miladizadpanah/UniQue) است که خودش بر پایه‌ی [vpn-ui](https://github.com/Sir-MmD/vpn-ui) و [3x-ui](https://github.com/MHSanaei/3x-ui) ساخته شده؛ با تشکر از سازنده‌هایشان.
