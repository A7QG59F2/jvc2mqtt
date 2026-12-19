# Changelog

Newest first.

## Unreleased

- **Shutting down no longer waits 90 seconds for Squeezelite.** On the Odroid a reboot could sit at "A stop job is running for squeezelite.service" for 90 s. Squeezelite plays into BlueALSA, but nothing ordered them, so at shutdown BlueALSA could stop first; Squeezelite then hung on its dead audio device until systemd killed it. The installer now adds `/etc/systemd/system/squeezelite.service.d/zz-stop-before-bluealsa.conf`: Squeezelite stops before BlueALSA and Bluetooth, and its stop timeout is 10 s instead of 90 s. Turning radio audio off removes the file again. I reproduced the 90 s once by stopping BlueALSA first; the fix is not yet seen on a real shutdown with music playing.
  After merging: on the board run `jvc2mqtt-install` (the garage board already has the same file from a manual fix; the installer rewrites it).
- **The repository moved to the `HomeAssDonkey` GitHub organisation.** Links and clone addresses in this repo now use `HomeAssDonkey/…` instead of `A7QG59F2/…`. The old addresses still redirect, so nothing breaks in the meantime.
  After merging: nothing required. To use the new address, update the repo URL on the board that runs the installer.

- **A Go version of the bridge** (`cmd/jvc2mqtt`): one program with nothing to install beside it, so it
  can also run on an Echo with TECHO5 and keep the radio's controls on the same device that plays to it.
  Same settings, topics and entities as the Python bridge. Against a simulated radio
  (`test/compare.sh`), both send exactly the same to MQTT and to the radio. Not run on the real radio yet.
  After merging: nothing changes on the Odroid; the Python bridge stays. To try the Go one, see *The Go
  version of the bridge* in the README, and stop the Python one first.
- New entity, **Volume percent** (`number.<prefix>_volume_percent`): the radio's volume as 0–100. Music
  Assistant can use it as the radio player's volume, so its volume (and Winamp's in Brassworks) turns
  the radio itself. The old Volume (0–50) is unchanged.
  After merging: on the Odroid, update the checkout and run `jvc2mqtt-install`, then follow *The
  player's volume = the radio's volume* in the README. Tested against a pretend radio, not the real one.
- `BT_ADAPTER` can now be the adapter's address (`AA:BB:CC:DD:EE:FF`) as well as a name like `hci0`.
  Linux can renumber adapters after a replug, a USB drop or a reboot; an address keeps pointing at the
  same one. The installer and `jvc2mqtt-check` also find the adapter on kernels where they wrongly
  reported none.
  After merging: on the Odroid, update the checkout and run `jvc2mqtt-install`. With two adapters
  plugged in, set `BT_ADAPTER` to the address of the one paired with the radio.
- Fix: the bridge now really uses `BT_ADAPTER`. It read the adapter's address from a file some kernels
  (including the Odroid's) don't have, then used whichever adapter Linux picked; with a second adapter
  plugged in, the controls went through the wrong one. If the adapter is missing it now says so and waits.
- Fix: the radio's media player is registered again after the adapter disappears and comes back
  (replug, driver reload), so the display and buttons keep working.
- Fix: `radio connected` and the Connected sensor only come on when the radio answers. A link it ignores
  is closed and opened again.
  After merging: on the Odroid, update the checkout and run `jvc2mqtt-install`.
- Fix: the radio link no longer drops when a message contains the byte `7c`. The bridge and `jvc-probe`
  now escape it. Before, while Bluetooth audio played (the radio sends about one message a second), the
  link dropped every couple of minutes with "Connection reset by peer".
  After merging: on the Odroid, update the checkout and run `jvc2mqtt-install`, which updates the code
  and restarts the bridge.
- CLAUDE.md spells out the coworker workflow (branch + PR, Adam merges, Home Assistant changes arrive as files).
  After merging: nothing.
- No Claude Code `.claude/settings.json` in this public repo. CLAUDE.md now tells Claude to ask, in each session that needs to push, whether to add the git-push rule. Every PR now carries a changelog entry (see CLAUDE.md).
  After merging: nothing.
