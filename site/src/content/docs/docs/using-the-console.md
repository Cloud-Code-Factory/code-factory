---
title: Using the console
searchTitle: Use the Code Factory console on a computer or a phone
description: "Find your way around the console: its side panel and windows, images, copying text, installing it like an app, and using it on a phone, with notifications."
---

The **console** is the page where you watch your jobs and answer them. This page covers its [side panel](#the-side-panel)
and windows, [installing it](#installing-the-console) like an app, what it shows
[when Code Factory isn't running](#when-code-factory-isnt-running), using it [on a phone](#on-a-phone), and [push notifications](#push-notifications).

## The side panel

The side panel, beside the desktop, has a rail of three buttons at its left edge:

- **Overview** shows the state of all the work in one place: what needs you, what is running, what failed, what is up
  next and what only a person can do, then your accounts and machines. It has the same sections as [on a phone](#the-overview-tab). Click what waits or
  runs to bring its window to the front, ready to type in; the panel stays on **Overview**. Click an item in **Up next** or
  **Human** to go to its repo's card in **Repos**.
- **Repos** shows each repo's card, with its queue, Auto, settings, and **Shell** and **Claude** terminals, then **Add repo**.
- **Terminals** shows everything running in Code Factory's tmux session, grouped by repo: each repo's jobs, then its
  [terminals](/docs/concepts/terminals/). **Clear finished** is at the top while a job has finished, and **[Other windows](/docs/concepts/terminals/#other-windows)** at the bottom.

**Repos** and **Terminals** list repos alphabetically by `owner/name`, ignoring letter case, as Settings does; a repo you
add takes its place among them. The config file keeps its own order, which is the order Auto fills repos in.

Click the button of the view that's showing to hide the panel and give the desktop the whole width; click any
button to bring it back. The **Overview** button shows an amber dot while a job or a Claude terminal needs you, and the
**Terminals** button counts the running jobs and open terminals, so you can leave the panel on any view, or hidden,
without missing anything. A browser new to the console opens the panel on **Overview**; after that it remembers which view was
showing, or that the panel was hidden. You add and set up accounts in **Settings › Accounts** (the gear at the top right).

## The desktop's windows

The taskbar lists the desktop's windows in alphabetical order, ignoring case, and **Tile**, **Cascade** and
**Auto tile** arrange them in the same order. **Auto tile** tiles again when a window
opens, closes, is minimized or comes back, and when the browser window changes size. A window you moved or resized by hand
stays there when only a banner above the desktop, such as an update's, comes or goes. What
[needs you](/docs/concepts/jobs/#statuses) never moves or resizes a window.

**Spotlight** makes the window in front big, at the desktop's full height, and puts the others in a column on its right,
in alphabetical order to start with. To change the big window, click a small one, in its title bar or its terminal: the
two trade places when you let go, no other window moves, and you can type in it at once. You can also use a small window
where it is: its buttons, selecting text, scrolling, dragging and resizing don't make it big.

A window you open here, or show from the taskbar, **Needs you** or a notification, becomes the big one. One you didn't
open here, such as a job Auto started or a terminal opened from another device, joins the column and leaves the keyboard
where it was. When the big window closes or is minimized, the one you used last takes its place.

When there are more windows than the column has room for, Spotlight minimizes the ones you used longest ago. They stay in
the taskbar, with a badge on one that needs you, and come back by themselves, the one used last first, when another window
closes or is minimized or the desktop gets larger. On a desktop too narrow for a column, only the big window shows. A
window you minimize yourself stays minimized until you show it.

Spotlight arranges the windows again when the big window changes and whenever Auto tile would, and leaves one you moved
or resized by hand in the same cases. A maximized window stays maximized until you restore it.

Only one of **Auto tile** and **Spotlight** is on at a time, and the browser remembers which. Turning Spotlight off by its
own checkbox tiles the windows once; **Tile**, **Cascade** and **Auto tile** turn it off too. Either way, the windows it
minimized come back.

### Which machine a window is on

An icon before the name, in the title bar and on the taskbar button, says which machine the window is on:

- **An Apple logo**: this Mac.
- **A server**: a [worker](/docs/workers/) of your own, a [Fly Sprite](/docs/fly-sprites/) you set up included.
- **A cloud**: a cloud worker, one that [Code Factory Cloud](/docs/code-factory-cloud/#cloud-workers) runs.

That goes for a job, a terminal and a tmux window Code Factory doesn't own, and for their rows in the side panel's
**Terminals** view. For a window on a worker, the taskbar button also has the worker's name in a tag after the window's.
A long name is cut short before the icon and the tag are; hover over the button for both names in full.

## Reconnecting a terminal

While a window's terminal is disconnected, its title bar has a refresh icon, **Reconnect the terminal**, on a phone too.
It's there when the connection was lost, when the terminal's worker can't be reached, and when the terminal couldn't be
set up. The first two also try again by themselves, waiting up to 30 seconds between tries; a terminal that couldn't be
set up doesn't. Click the icon to try now: it reconnects only that window's terminal, without reloading the page, and
spins while a try is under way. It isn't there once the session, or a
[remote device's access](/docs/remote-access/#what-ends-a-devices-terminal), has ended.

## Adding images to a Claude window

Paste an image into a Claude window (a job's session, or a [terminal](/docs/concepts/terminals/) running Claude), or drop an
image file on it, and it lands in Claude's prompt as **[Image #1]**, for you to write around and send. On a Mac, paste with
Cmd-V. On a touch screen, tap **+** beside the compose box to pick images, or paste one into the box. It works the same
from another device, and for a session on a [worker](/docs/workers/): Code Factory copies the image to the machine the
session runs on.

It takes PNG, JPEG, GIF and WebP images of up to 10 MB each. When one can't be added, the window says why at its bottom
right. When what you copied has text too, as cells from a spreadsheet do, the text is pasted instead. While an image is
on its way, Enter and **Send** do nothing, so the prompt doesn't go without it; if the connection drops meanwhile, the
image goes in once the terminal is back.

The images are kept in Code Factory's own folder on that machine, never in the repo, and are deleted when the session's
window closes. A shell takes no images, and neither does a tmux window Code Factory didn't open.

## Copying text from a terminal

Drag over text in a terminal and let go: it's copied to the clipboard. In a shell, the highlight then disappears, unless
your tmux has the mouse off: then it stays, and Cmd-C copies it. Claude Code says so with a message of its own, and a
shell at the bottom right of its terminal: **Copied 42 characters to clipboard**. A Cmd-C copy shows no notice.

On a Mac, Option-drag makes a selection that stays highlighted whatever the app does with the mouse, and Cmd-C copies
it. On other systems, hold Shift instead, then right-click the selection and choose **Copy**:
Ctrl-C goes to what runs in the terminal, and may stop it.

A browser may refuse a copy it didn't see you ask for. Safari, for one, copies only on a click or a key press. Then
nothing reaches the clipboard, and a shell says **Couldn't copy: the browser refused**: use Option-drag and Cmd-C
instead.

An app in the terminal never reads your clipboard. It can put text there only just after you click or type in the
terminal, so a program a job runs can't set it while you're working elsewhere.

## Icons in your prompt

A shell prompt such as oh-my-posh's or starship's draws icons that only a Nerd Font has. They show in the console's
terminals on any device, a phone too, with no font to install: a device that has none of the common Nerd Fonts gets the
icons from the console, the first time a terminal shows one.

## A terminal open on two screens

A terminal has one size, however many screens show it, and **the screen in use sets it**: the one where you last opened
the terminal yourself, tapped, clicked or scrolled it, or sent it anything, from the key bar and compose box too. So a shell you
open on your phone fits the phone, even with the console open on your Mac, and fits the Mac again once you click or type
in it there. Until then the other screen may show it narrower than its window, or cut off.

A console that only shows the terminal doesn't change its size: not by opening it by itself, connecting again, or having
its window resized. When you come back to the page, only a terminal that is full screen, as on a phone, takes the size.
When the screen in use closes, another one still showing the terminal takes over. A terminal you attached to tmux
yourself counts as a screen too, and takes the size when you use it.

## Open in Claude

Every Claude session starts with Remote Control on, so it also shows up in the Claude app. Each Claude window has **Open
in Claude** in its bar, on the desktop and full screen on a phone. It opens that session in the Claude app at
`claude.ai/code`: on a phone with the Claude app it opens in the app, so you can carry on the conversation there and
keep the console for the queue, jobs and notifications. A shell has none.

When Code Factory can't find the session (it has only just started, say), **Open in Claude** opens the Claude app's
list of sessions instead, where it shows under its window's name. For a session on a [worker](/docs/workers/), Code Factory
looks it up on the worker.

## Resource use

The console's header shows this Mac's CPU (over all its cores), the memory in use of the total, and the memory pressure,
such as `CPU 34%  21 GB / 32 GB  pressure normal`. With workers, it shows a [Machines chip](/docs/where-jobs-run/#the-machines-chip) instead,
which opens to every machine's figures. On a phone, the header's figures condense to a chip of CPU
and memory percent, such as `34% · 67%`, that opens to the full figures.
[Overview](#the-overview-tab) lists each machine's. The figures turn amber when memory pressure
rises or the CPU stays near full, and red at critical memory pressure. At critical pressure Auto also holds back by
itself on that machine (a [memory pause](/docs/concepts/jobs/#why-isnt-anything-starting)). Each running job and each
open terminal shows its own share on its row, a job on a worker of that worker's machine. The figures are current
values, read each time the console refreshes; CPU shows `–` until it has two readings.

## When this Mac is slow

While the Mac is slow to answer, as when several jobs build at once, one banner at the top of the console says **This
Mac is slow. Running jobs carry on; Code Factory checks them less often.** When Auto is on in a repo that may use this
Mac, it adds **Auto starts nothing new here**: jobs still go to
[workers](/docs/where-jobs-run/#while-this-mac-is-slow). On another device it says **The Mac is slow**. It goes by itself once the Mac has kept up for a minute. A memory pause has a line of its own. See
[what it means and what to do](/docs/faq/#this-mac-is-slow).

## Installing the console

The console can be installed like an app, in the Dock on a computer or on the Home Screen of a phone or tablet. It
then opens on its own, without the browser's toolbar. It can be installed **on this Mac's own console** and **at the
[Internet level](/docs/remote-access/#the-levels)** of remote access, not at the LAN level (see
[Why not at the LAN level](#why-not-at-the-lan-level)).

The console suggests it: wherever the browser can install it, a banner at the top of the console says how, the first
time. Its **✕** closes it for good in that browser. The same offer stays in **Settings › Remote access**, under
**Install the console**, until the console is installed.

- **Safari on an iPhone or iPad**: tap **Share** in Safari's toolbar, then **Add to Home Screen**, then **Add**. There
  it's also what lets the device get [push notifications](#push-notifications).
- **Chrome or Edge** on a computer, and **Chrome on Android**: choose **Install**, then confirm in the browser's own
  dialog.
- **Safari on macOS** (Sonoma or later), at the Internet level: choose **File › Add to Dock**, then **Add**, and sign
  in with your passkey in the app. On this Mac's own console Safari isn't offered it: a Dock app keeps none of
  Safari's sign-in, and that console has no passkey to sign in with. Use Chrome or Edge there.

Firefox can't install the console, so nothing is suggested there.

**Quit Code Factory** in the menu bar menu also closes the console installed in Chrome or Edge from this Mac's own
address, when it's this Code Factory that serves it: not when the menu says **Running already**, **Didn't start** or
**Stopped**. Browser tabs stay open, and so does a console installed from the Internet level's address. An update started
from the console or the menu bar leaves the installed console open.

The installed console opens on a splash screen, the robot from the app's icon, until it's ready. If you added the
console to an iPhone's or iPad's Home Screen before it had one, the device may show a blank screen first: iOS takes the
picture it opens with when you add the console. To get it, remove Code Factory from the Home Screen and add it again. That
means signing in with your passkey again there, and turning notifications on again.

### Why not at the LAN level

Browsers allow installing the console, and push notifications, only on a secure (HTTPS) page. The LAN level is plain
HTTP on an address, so it offers neither: use the Internet level for them. This Mac's own console can be installed because
browsers count `127.0.0.1` as secure.

## When Code Factory isn't running

With Code Factory stopped, the console on this Mac says **Code Factory isn't running. Open it from Applications to
continue.** On another device it says **Can't reach Code Factory**, as it can't tell why: this Mac may be asleep or
offline, Code Factory may not be running, or the device itself may be offline. Either way the page checks again every few
seconds, and the console comes back by itself, where you were, once Code Factory answers. **Refresh** checks at once, and
says **Still no answer.** if there is none.

You see the same message when you open the console meanwhile, installed or in a browser tab, if that browser has opened it
before while Code Factory was running. At the [LAN level](/docs/remote-access/#the-levels) only a console that's already
open shows it, and opening one gives the browser's own error page: browsers allow what it takes only on a secure page.

## On a phone

To set up a phone or tablet:

1. On this Mac, turn on [remote access](/docs/remote-access/). The LAN level is enough to use the console at home. The
   Internet level works from anywhere, and is the one with push notifications.
2. On the phone, open the console: at the LAN level with the
   [remote link](/docs/remote-access/#the-remote-link-and-the-remote-token), at the Internet level by
   [adding a passkey](/docs/remote-access/#adding-a-passkey).
3. To open terminals and type into sessions from it,
   [allow the live terminal](/docs/remote-access/#what-a-remote-device-can-and-cant-do) on this Mac.
4. At the Internet level, [install the console](#installing-the-console) on the Home Screen, open it from there, and
   [turn on its notifications](#turning-them-on).

### The three tabs

On a screen 900 pixels wide or narrower (a phone, or a tablet held upright), the console has no desktop. A tab bar
along the bottom has three tabs: **Overview**, **Repos** and **Windows**. The console opens on **Overview**; loaded at a
window's link (a reload, a notification's tap), it opens on that window, with **Windows** behind it. The badge on
**Overview** counts every job and Claude terminal waiting on you, and shows from every tab.

The header above them takes two lines: the title, the [machines' figures](#resource-use) and the **Remote** chip, then when
[all repos should finish](/docs/concepts/accounts-and-usage/#all-repos), **Paused** while starting is paused, and the Pause
or Play, Guide and Settings icons. Code Factory's version isn't there as it is on a wider screen: it's at the bottom of
**Settings**, on any screen.

### The Overview tab

![Overview on a phone: two jobs that need you, one of them with Merge, two running, one failed with Resume and Dismiss, what is up next in three repos, three human issues from two repos, an account at its usage cap, and the Mac and two workers with their CPU and memory](../../../assets/shots/overview-phone.png)

**Overview** is one page to scroll, and the same as the side panel's view on the desktop. It names
work by the title of its spec, issue or pull request, and leaves out a section with nothing in it. From top to bottom:

- **Needs you**: every job and Claude terminal waiting on you, the longest waiting first, with why and for how long. Tap
  one to open its window. **Merge**, and **Close** and **End job** for a job with [nothing to build](/docs/concepts/jobs/#nothing-to-build),
  are on the row.
- **Running now**: every other running job, with its repo, the machine it's on, for how long it has run and its status,
  or **worker unreachable**. The icon before the title says
  [which machine](#which-machine-a-window-is-on) too. Tap one to open its window.
- **Failed**: failed jobs, the last started first, each with its error, **Dismiss** and, where it
  applies, [**Resume**](/docs/concepts/jobs/#resuming-a-job). They have no window to open.
- **Up next**: the next queue item of each repo that has one, with whether the repo's Auto is on, off or paused, and a line
  above them when Auto is paused in every repo. Tap one to go to the repo's card in **Repos**, where **Start** is. The tap itself starts
  nothing.
- **Human**: every repo's [human issues](/docs/concepts/queue/#the-human-and-waiting-sections), which only a person can
  do, in one list, the oldest first, each with its repo. It shows the first 5, and **Show all** shows the rest. For a repo whose card has its **Human** section on
  [**Mine**](/docs/concepts/queue/#all-and-mine), only yours are here. Tap one to go to the repo's card in **Repos** with
  that section open; the tap starts nothing.
- **Accounts**: what is left of each account's [usage](/docs/concepts/accounts-and-usage/) windows, such as
  `5 h 62%, 7 d 48% left`. One at its usage cap, or that can't start jobs, is marked in amber and says why.
- **Machines**: a line for this Mac and for each [worker](/docs/workers/), with its CPU and memory, amber or red as in the
  header. The dot by a name says how the machine is, and the icon [which kind](#which-machine-a-window-is-on) it is. By a
  worker, green is OK, red is a **problem**, and grey is one **checking** or **being set up**, in words too for all but OK.
  By **The Mac**, the dot is green, or grey while the Mac is slow. A worker whose figures can't be read, such as one that's asleep, shows `–` in their place. A line for a
  [cloud worker](/docs/code-factory-cloud/#billing-usage-and-the-spend-cap) also has its usage this month.

With nothing running, waiting on you or failed, a line at the top says all is quiet, whatever **Human** lists. Before you add a repo, the page
points you to **Repos**. Shells, reviews that don't wait on you and finished jobs are in **Windows**.

Rows move as work comes and goes, so for half a second after they do, a tap on **Overview** does nothing, and neither
does a double tap's second tap. A tap meant for one job then doesn't land on another's **Merge**. If a tap seems ignored, tap again.

### Repos and Windows

**Repos** holds the side panel's **Repos** view: each repo's card, with its queue, **Start**, **Shell** and **Claude**.

**Windows** takes the place of the side panel's **Terminals** view, and lists every window: each running job's session
and each [terminal](/docs/concepts/terminals/).

- Windows that wait on you come first, in alphabetical order, then all the others, also in alphabetical order.
- Each row shows the window's name, its repo and its status; one waiting on you also says why. The icon
  before the name says [which machine](#which-machine-a-window-is-on) it's on, an Apple logo for this Mac. The row
  names a worker too, unless it's a tmux window Code Factory doesn't own.
- A row also shows what the **Terminals** view shows of it: for a job, its issue links, its pull request, its CPU and
  memory while it runs, and its error if it has one; for a blank terminal, its CPU and memory; for a triage or explain terminal, its
  issue link; and for a review terminal, its pull request link.
- A running job whose window closed keeps its row, and so does a Claude terminal that needs you after its window closed
  (its terminal ended while the session runs on). A tap opens the window again.
- After the windows, a **Finished** section lists the jobs that aren't running any more (merged, failed, stopped),
  each with its status, issue links, pull request and error, **Merge** and **Resume** where they apply, **Dismiss**, and
  **Clear finished** above them. A finished job that still waits on you is listed there only, and says why.
- With nothing open and nothing finished, the list points you to **Repos**.

Tap a row to open its window full screen; opening a terminal does the same. The console's header makes way for the
window's own bar: a back chevron, its machine's icon, the window's name, its status and its buttons (such as **Merge**, the hand that
stops a job, and the X that [closes a terminal](/docs/concepts/terminals/#closing-a-terminal)). While the on-screen
keyboard is up, the window fits the space above it, so the line you type on stays in view. The back chevron, the browser's
Back or your phone's back gesture take you back to the tab you opened it from, **Overview** or **Windows**, scrolled where
you left it. Back from a terminal you opened in **Repos**, or from a window the console was loaded at, goes to **Windows**.

Turning a tablet, or resizing the browser past 900 pixels, switches between the desktop and the tabs without closing
an open window or its connection. A terminal that loses its connection, as when the phone sleeps, [connects again by
itself](/docs/remote-access/#when-a-terminal-loses-its-connection).

### Typing on a phone

On a touch screen (a phone or a tablet, in either layout), a live terminal has two more rows under it, just above
the on-screen keyboard:

- A **key bar** with the keys a phone's keyboard lacks: **Esc**, **Tab**, **⇧Tab**, **^C**, the four arrows and
  **⇧⏎**. Each sends its key to the session as if you'd typed it, so you can pick an answer to a Claude prompt with
  the arrows, cancel with Esc, or switch mode with ⇧Tab. **⇧⏎** starts a new line without sending: in the compose box
  while you're typing there, and in Claude's prompt otherwise. Tapping a key leaves the keyboard up. The bar scrolls
  sideways if it doesn't fit.
- A **compose box**, an ordinary text field with **Send**, for typing, pasting or dictating a whole line, with the
  keyboard's autocorrect and suggestions: nothing reaches the session until you send it. **Send** (or the keyboard's Enter) sends its text followed by Enter, and an empty
  **Send** is Enter on its own, which is how you answer a prompt with Enter. Pasted text of several lines goes in as a paste would.

To type key by key instead, tap the terminal itself. In a Claude window, two quick spaces after a word type a full stop
and a space there, as they do elsewhere on a phone. With a mouse and keyboard neither row shows.

In a Claude window, **+** beside the compose box adds [images](#adding-images-to-a-claude-window) from the phone.

### Reading on a phone

On a touch screen, swipe down on a terminal to scroll back through what the session printed, and up to come forward
again; scrolling forward past the end takes you back to the live screen. While you're scrolled back, the terminal
shows **Back to live**, which takes you straight there, as sending from the key bar or compose box does. In a window
where Claude is running, a swipe scrolls Claude's conversation itself, as a mouse wheel does on a desktop, so there's
no **Back to live**: swipe up to come back down, or just type. Pinch with
two fingers to make the terminal's text larger or smaller: the size you pick is kept on that device, for every
terminal. The text grows only as far as the terminal still fits, so a large size kept on a wide screen shows smaller on
a narrow one, and grows back when there's room, such as when you turn the phone. A tap still brings up the keyboard; a swipe doesn't.

## Push notifications

A phone or tablet that signs in at the [Internet level](/docs/remote-access/#the-levels) can get **push notifications**:
the same notifications this Mac shows, on the device too. They're for when a job or a [Claude
terminal](/docs/concepts/terminals/#when-a-claude-terminal-needs-you) you opened **needs you**, when a job **fails**,
and when [**a device signs in**](/docs/remote-access/#when-a-device-signs-in). Tapping one opens the console at the job's or terminal's window (or at the console
itself, for a sign-in). If the device's passkey session has ended, it signs in at `/login` first and then lands there.

![A phone's console at the Internet level, offering to turn on its push notifications](../../../assets/shots/remote-push.png)

### Turning them on

On the device, sign in at `https://<your hostname>`, then open **Settings › Remote access** and choose **Turn on
notifications** in **Push notifications**. The browser asks whether to allow notifications: choose **Allow**. Choose
**Turn off notifications** there to stop them on that device.

On an **iPhone or iPad**, only a console [added to the Home Screen](#installing-the-console) can get notifications (iOS and
iPadOS 16.4 or later). In Safari the section shows how to add it in place of the button: then open Code Factory from the
Home Screen, sign in with your passkey, and turn notifications on there.

On this Mac, the console's **Passkeys** lists under each passkey the devices its **push notifications go to**, by
browser and device (such as **Safari on iPhone**) and since when: a synced passkey (in iCloud Keychain, say) can turn
them on on more than one. Each device turns its own on and off. A device's notifications belong to its passkey:
**revoking the passkey turns them off for good**, and its devices get nothing more. [Signing
out](/docs/remote-access/#sessions-signing-out-and-revoking) turns them off too.

### How they're sent

Code Factory sends them itself, through the push service of the device's own browser (Apple's, Google's, Microsoft's or
Mozilla's, and no other address), with no other service in between: no ntfy, Pushover or the like sees what your
sessions are doing. Each notification is encrypted for that device, and signed with a key Code Factory made for itself,
kept in `~/.config/code-factory/push-key.pem`, readable by your user only. Only its public half ever reaches a browser.

This Mac has its own notifications, so the console on it offers no push notifications. Its own don't change, and a
device that can't be reached never delays them. If a device's push service says its subscription is gone (the app was
removed, say), Code Factory forgets it; turn notifications on again on that device.