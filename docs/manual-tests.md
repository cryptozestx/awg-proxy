# AWG Proxy GUI manual tests

Run these on a real macOS machine (>= 12.0) before tagging a GUI release.

1. Launch the .app by double-clicking `awg-proxy-gui.app` from Finder.
   Expected: window appears, status dot is red, power button disabled.
2. Click "Импорт .conf" and pick a valid `my_vpn.conf`. Expected: status
   card shows the config name; power button enabled.
3. Add a domain rule (`*.example.*`), an IP rule (`203.0.113.10`) and a
   CIDR rule (`198.51.100.0/24`). Expected: rows appear in the table and
   `~/Library/Application Support/awg-proxy/rules.conf` contains the three
   lines.
4. Click "Импорт…" in the rules card, pick a `.rules` file that has one
   duplicate, one malformed line and one valid line. Expected: toast reports
   `Добавлено 1, пропущено 1, ошибок 1`. Table contains the new valid rule
   only.
5. Click "ВКЛ". Expected: macOS prompts for the administrator password,
   the status dot turns gray (transitioning) and then green within 10
   seconds.
6. Open a terminal and run `curl https://ipinfo.io/json`. Expected: the
   reported IP matches the VPN server.
7. Click "ВЫКЛ". Expected: status dot returns to red within 5 seconds;
   `curl https://ipinfo.io/json` now reports the original ISP IP.
8. Quit the app while the proxy is running (Cmd+Q). Expected: the tunnel
   tears down cleanly: no leftover routes (`route -n get default` shows the
   pre-tunnel gateway) and DNS is restored.
9. Quit the app while the proxy is stopped. Expected: window closes, no
   privilege prompt is shown.
10. Re-launch the .app; the previously imported config and rules are still
    listed (state persisted across launches).
