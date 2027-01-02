---
title: Wall display
searchTitle: Show Code Factory on a wall display, a TV or a Raspberry Pi
description: Show what Code Factory is doing on a screen that's always on, such as a Raspberry Pi's, a monitor or a TV, with a link that opens nothing else.
---

A **wall display** is a page for a screen that's always on, such as a small screen on a Raspberry Pi, a monitor or a
TV. It shows what Code Factory is doing, and can't change anything: there is nothing on it to press.

![A wall display: two running jobs and when they should be done, one failed, what is up next in three repos, and at the foot a graph of the CPU and memory of the worker it is on, the accounts, the other worker and the Mac](../../../assets/shots/wall-display.png)

## What it shows

- **Needs you** takes over all but the foot of the screen as soon as something waits on you, with what has waited longest
  large.

  ![A wall display with Needs you over all but the foot: a job that has a question, large, with how long it has waited, under it one that asks for permission, and one more running with when it should be done](../../../assets/shots/wall-display-needs-you.png)

- **Running now** lists each running job, the machine it runs on, for how long, and its status. The icon
  before the title says [which machine](/docs/using-the-console/#which-machine-a-window-is-on) too: an Apple logo is the
  Mac.
- **When it should be done** is beside the number of running jobs, such as `done ~3:04 PM (in 34m)`, with the date first
  when that isn't today. It is the finish time over all repos that the console shows at its top, by this Mac's clock.
  [Accounts and usage](/docs/concepts/accounts-and-usage/#all-repos) says how it is worked out. When the console has
  none, or no job runs that isn't waiting on you, it isn't there.
- **Failed** is a line that stays until you dismiss the job in the console.
- **Up next** is the next item in the queue of up to three repos, those with Auto on first.
- At the foot are how much is left of each account's usage limits, the workers and the Mac, with the CPU and memory each
  machine uses now, where that is known. The figures turn amber or red when the console's do. A
  [cloud worker](/docs/code-factory-cloud/#billing-usage-and-the-spend-cap) also has its usage this month.
- **The dot** by a machine's name says how it is, and the icon after it
  [which kind](/docs/using-the-console/#which-machine-a-window-is-on) of machine it is. By a worker, green is OK, red is a problem, and grey is one being checked or
  set up, with a word for anything but OK. By **The Mac**, green means it answers the display, and grey that it is slow to.
- **On a worker's own screen**, that worker has a line of its own: its dot and icon, and two graphs of its CPU and memory over the last
  30 minutes, with a gap for any time without figures. The graphs start empty when Code Factory starts.

The graphs show only on a [worker's](/docs/workers/) own screen, whether you set the display up from Settings or by hand. This
Mac tells which worker it is by the address the display asks from, so there is nothing to set. A TV, a tablet or any
other screen that isn't a worker shows every machine's current figures and no graph, and so does one whose address more
than one worker has.

When this Mac is slow to answer, the last data stays up, what needs you included. Once it
is over 15 seconds old, a line at the top says so, and the age counts up: **The Mac is slow to answer. Last updated 40s
ago.** After 75 seconds without an answer, the whole screen gives way to **Can't reach the Mac**, with the time it last
answered. The page goes back to normal by itself on the next answer. One that has just been opened says **Connecting to
the Mac…** for up to 75 seconds.

After an update of Code Factory the display loads its new page by itself. If that takes over 15 seconds, the last data
stays up, with its age and **Code Factory was updated: loading its new page**, until the new page is there.

The page is made for 800 × 480, and fills any larger screen. It goes light or dark with the device, unless
you [choose one](#light-or-dark) for every screen.

:::caution[Titles are readable on the screen and on the network]
Anyone who can see the screen can read all that a wall display shows, the titles of your issues and pull requests in
private repos included. It works at the LAN level, which is plain HTTP, so anyone who can watch the network's
traffic can read them too, and take the display link's token, which opens the wall display and nothing else.
:::

## Its settings

Everything about the wall display is in **Settings › Wall display**, in the console on this Mac only: the display link,
night hours and light or dark, which are for every wall display, then the workers that have one, and setting one up on
another.

![The console's Wall display settings: the display link, night hours, and light or dark, then a worker that has a wall display and a menu to set one up on another](../../../assets/shots/settings-wall-display.png)

## Creating and opening the display link

The wall display works only while **On this network** (the [LAN level](/docs/remote-access/#the-levels)) is on, never at
the Internet level.

1. In the console on this Mac, turn on **On this network** in **Settings › Remote access**, if it is off.
2. Open **Settings › Wall display** and choose **Create a display link**.
3. Confirm it in the menu bar app's dialog, or with `code-factory remote confirm`.
4. Choose **Show the display link and its QR code**, and open the link in the browser of the screen.

Every screen uses the same display link. The page keeps its token in that browser, apart from the console's, so later
the address without the token (`http://<this Mac>:7391/display`) is enough there. The page with the link shows it with
this Mac's address and with its `.local` name. Use the name if the address can change, and keep to the one you opened: a
browser keeps the token for each separately.

## Dimming it at night

In **night hours**, every wall display dims while nothing happens. They are off until you turn on **Night hours** in
**Settings › Wall display** on this Mac. That fills in 22:00 to 07:00, by this Mac's clock.
To change them, set the two times and choose **Save night hours**. They can go past midnight.

- **It dims** once 5 minutes have passed with no activity: the same page on a dark background, at about a quarter of the
  brightness, in light mode too.
- **It brightens** for 5 minutes, within a few seconds, when something starts to need you, or a job starts, finishes or fails. A job
  that goes on running doesn't brighten it, nor does something that goes on waiting on you: it dims again with
  **Needs you** still on the screen.
- **While this Mac is slow to answer or can't be reached**, it stays as it was, dimmed or bright, even past the end of night hours.

Only the page darkens. The backlight of an LCD still glows behind it, so the screen isn't black in a dark room.

## Light or dark

**Light or dark** in **Settings › Wall display** is one choice for every wall display, including those you opened by hand:

- **Match each screen's device**, unless you choose another: each page is light or dark as its device is. On a worker, that
  is its desktop's light or dark setting.
- **Light** or **Dark**, whatever the devices are.

It is saved as you pick it, and every screen follows within seconds, with nothing run on any worker. In
[night hours](#dimming-it-at-night) the displays still dim, whichever you chose.

## Replacing and revoking it

Both are in **Settings › Wall display** on this Mac, and neither signs a console out:

- **Replace the display link** makes a new one, once you confirm it as above. Every wall display stops, and needs the
  new link.
- **Revoke the display link** stops every wall display at once.

A wall display [set up from Settings](#on-a-worker-from-settings) can be sent the new link from here: once you have
confirmed it, **Send the new link to** names the workers that still have the old one. One that couldn't be reached is named
with the reason, and stays offered. Revoking changes nothing on them: they show nothing until there is a new link.

A wall display whose link no longer works says so, and stops asking this Mac.
[Rotating the remote token](/docs/remote-access/#signing-every-device-out) leaves wall displays working.

## On a worker, from Settings

A Raspberry Pi that is a [worker](/docs/workers/) and has a screen can show the wall display on it, set up from this Mac's
console. In **Settings › Wall display**, choose the Pi under **Set up on a worker**, which lists your own Linux workers whose
[setup checklist](/docs/add-a-worker/#the-setup-checklist) is finished. **Set up** then looks at the Pi and changes nothing. It needs:

- **On this network** turned on, and a [display link](#creating-and-opening-the-display-link).
- Raspberry Pi OS with its own desktop, labwc, and Chromium, both there unless you chose the Lite version.
- A connected screen.
- The user sessions run as, logged in to the desktop now and automatically at each start.
- The Pi to reach this Mac's wall display over the network.

Each thing that is missing is named with the step that fixes it, which is yours to do: Code Factory changes none of them.
Screen blanking that is on is only a warning. With nothing missing, you see the commands, and **Run these commands** runs
them. The display opens on the screen at once, with no restart, and running sessions go on. From then on it opens each time
the Pi starts, once this Mac answers. It opens this Mac by its `.local` name, or by its address when the Pi can't find that
name. If it uses the address and that changes, choose **Repair**.

![A worker chosen in the console's Wall display settings, before its display is set up: a warning that the screen goes blank after a while, who can read the display token, and the commands to run](../../../assets/shots/workers-wall-display.png)

:::caution[Sessions on that worker can read the display token]
The display runs as the same user as the sessions there, so a session can read its token. The token opens the wall display
and nothing else, but the display shows the titles of all your repos' work, also of repos you don't allow on workers. If
that is too much, [set it up by hand](#on-a-raspberry-pi-by-hand) with a user of its own.
:::

It uses no `sudo`, and writes only files of its own: the folder `~/.code-factory/wall-display`, with a page that opens the
display link, readable by that user alone, a start script and a browser profile apart from yours, and
`~/.config/autostart/code-factory-wall-display.desktop`, which starts it with the desktop.

Once it is set up, the Pi is under **Workers with a wall display**, which says whether its browser is open and when the Pi
last read what it shows, and has:

- **Repair**, which checks the Pi again, writes the files again and opens the display again.
- **Remove**, which closes its browser and deletes its files and that browser's profile, and nothing else.
- **Check the display**, which asks the Pi again how its display is.

## On a Raspberry Pi, by hand

Set a Pi up by hand when it isn't a worker, or to keep the display apart from a worker's sessions. With Raspberry Pi OS
and its desktop, Chromium can show the wall display full screen from boot:

1. In `sudo raspi-config`, have the Pi log in to the desktop by itself, and turn screen blanking off.
2. Open the display link once in Chromium on the Pi.
3. Add this to `~/.config/labwc/autostart`, with your Mac's name or address as in the link you opened:

   ```sh
   (
     url=http://studio.local:7391/display
     until curl -fs -o /dev/null "$url"; do sleep 5; done
     chromium --kiosk --noerrdialogs --no-first-run --force-dark-mode "$url"
   ) &
   ```

- The `until` line waits for the Mac, which may be off or asleep when the Pi starts: Chromium itself wouldn't load the
  page again. Once the page is open it keeps trying on its own.
- `--force-dark-mode` makes the page dark while [**Light or dark**](#light-or-dark) is **Match each screen's device**. Leave it out to
  match the desktop.
- The address there has no token on purpose: other users of the Pi can read a running command's arguments.

If the Pi is also a [worker](/docs/workers/), run the browser as a **different Linux user** from the one sessions run
as. A session can read its own user's files, the browser's stored token among them.
