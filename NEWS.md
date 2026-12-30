# What is new

<!-- Porchlight shows these lines to people. A new thing is "- What you can do now: why it helps, and where it is."
What was wrong goes under "### Fixed": "- How it is now: how it was." Say everything that people can notice. -->

## v1.21
- Read the graphs on your Overview: Point at one or tap it, like on every other page. Its title still opens it.
- See the number beside each dot: In every graph with up to three lines, in the color of the line.
- Read a graph with your finger in peace: What you tapped stays for 10 seconds, or until you tap somewhere else.
- See what a calm CPU does: Its graph ends at 10, 20, 40 or 60% when that is enough. Before, it was a flat line at the bottom.
- Push a small card away with your finger: Up or to the side. A tap still closes it too.
- Know when a limit is over already: A line under the number says so before you wonder about the message, like "It is 50 °C now, so you get a message right away."
- Find where messages go under a shorter name: "Where they go" in Settings is now "Send to".
- Find the page that you share under its own name: "A page to share" in Settings is now "Porch window". Its address and your links stay the same.
- Find Porchlight on Docker Hub too: As dhanmina/porchlight, the same image. Your updates still come from GitHub.
- Start with a calm Overview: A new home does not show temperatures there. Yours stays as it is, and you choose in Settings, Overview.

### Fixed
- The page that you share opens and closes by itself for others: Before, who had it open while you turned it on had to load it again.
- Long times without a check from before v1.20 are grey too: The graph says "Not checked". Before, it was an empty hole.
- A limit must make sense: From 10 to 100%, and from 30 to 100 °C. Before, 1% and 1 °C were fine, and a message came all the time. Such a limit goes back to the normal one with this update.
- Too hot is always red on your Overview: Before, with temperatures turned off, nothing showed there.
- A long press on a graph does not mark the text around it: Before, it did on a phone.
- The scrollbar does not lie over the lower menu on a phone: Before, it did.

## v1.20
- Know when your server was off: After a power cut you get one message without a sound, with how long it took and what is still down. A box on your Overview says it too.
- See in every graph when nobody checked: That part is grey, with "Off" or "Not checked". It never counts as down.
- Read why a number is too high: The message says your limit, what is normal, and what Porchlight sees, like "Only this drive is warmer" or "Most of it is media, 6 GB".
- Keep years of history in a small file: It needs about a fifth of the space, and your backup is much smaller too. The change happens at the first start.
- Let others see the page that you share live: It changes by itself every 10 seconds, and says so when your server cannot be reached.
- Find every setting faster: The menu has three groups, and Alerts has headings. "Pause everything" is the first line there.
- Choose what makes a sound at night from a list: With search, "Choose all" and "Choose none", in Settings, Quiet hours.
- Write a note for others right on your Overview: When something on the page that you share is down.
- Look at your servers in peace: What you know about leaves the top of your Overview. Its line says "Down, you know", and "Tell me again" is on its page.
- See which time a graph on your Overview shows: The menu has a check at the chosen one.

### Fixed
- A message about very many things arrives: Before, with 90 long names, it was too long for Telegram and never came.
- "Undo" goes back to before your first change: Before, it went back only one step.
- After a start, Porchlight is calm for 30 minutes: Before, it could say that a website is slow, or that the name of a website is wrong, while the internet was still waking up.
- "No problems" tells the truth after a power cut: Before, an app said "No problems in 365 days", and nothing about the hours without a check.
- A server that started again is noticed: Also when Porchlight went off together with it.
- Looking at a graph saves nothing: Before, the buttons for hour, day, week and month changed the graph on your Overview.
- "Check now" for updates says why it did not work: Before, it said nothing.
- The card after a switch in Updates says what you changed: Before, it only said "empty".
- Each number in Compare stands under its name: Before, a long sentence pushed them to the side.
- A small card never covers the last line of the settings: And it goes away softly.
- A wrong link to the page that you share has a proper page: Before, it was only "404 page not found".
- When the page that you share is off, you see that it is off: Before, it looked to you as if others could open it.

## v1.19
- See what you changed, and take it back: A small card says it, like "Disk is above: 90%, before: 85%", with "Undo".
- Hear when something works again: A new message without a sound. Choose how in Settings, Alerts, "When it works again".
- One message for something that goes up and down: Its number goes up, and you do not get ten messages.
- One message when many things go down in the same moment: With all their names.
- Know in the morning what broke at night: One message with a sound when your quiet hours end, if something is still wrong.
- Hear about a full disk again at 95%: Before that, a reminder comes after a day, then every week. "I know" stops it.
- Hear when Porchlight cannot tell: After 10 minutes, also when a container is gone from Docker, or its helper stopped.
- Hear when nobody watches Porchlight any more: When the device that did it is silent for an hour.
- See an hour, a day, a week or a month everywhere: The same four buttons on every graph, and a small menu on your Overview.
- See from when to when a graph goes: The line under it says that, and if there is no older history yet.
- Add things faster: The name and "Runs on" are filled in, and you only change them if you want.
- See how your home is right after you sign in: The porch light goes on, or it is red and says what is down.
- See if this version runs well: Settings, Updates, "Something wrong with Porchlight?" counts errors, restarts and messages.

### Fixed
- No message gets lost: Before, "A new device signed in" did not come when the internet was away at that moment.
- The history of a container is safe: Before, turning off its switch deleted it without asking.
- A container that is gone stays in Porchlight until you know: Before, it disappeared after 5 minutes with its history.
- You hear when Telegram stops working: Your other way says so. Before, only the page did.
- A certificate that ends in two weeks makes no sound any more: It comes between 9 AM and 9 PM, like everything that can wait.
- A temperature around your limit is one message: Before, it could be a new one every few minutes.
- "Everything is working" is said only when it is sure: Before, also while something did not answer yet.
- Old numbers do not look like new ones: When Porchlight does not answer, its page says from when they are.
- The number of problems is the same everywhere: Before, "3 problems" could stand above "Problems (4)".
- Many problems do not fill the screen: One is open, and the others are one line each.
- What is not on your Overview is in the right list: Before, two servers could stand under "Apps".
- An empty list says what it means: "No problems", and not "Nothing here".
- A new DNS server is not always called "Pi-hole DNS": And two ports of one server have different names.
- "Too many tries" says how long to wait: Before, you had to guess.
- You know why you have to sign in again: Before, the sign-in page came without a word.
- Paste a spare code in any box at the sign-in: Before, the box for the 6 digits cut it off, so it could not work.
- Graphs keep the names of your drives after a restart: Before, a graph could say "a drive".

## v1.18
- Share a page with others: They see if things work, without your password. Turn it on in Settings, A page to share.
- Say what is going on: Write a short note on that page, and it goes away when everything works again.
- Make your sign-in safer: Porchlight can ask for a code from your phone after your password. Turn it on in Settings, Password and backup.
- Sign out a lost phone: See every device that is signed in, in the same place.
- Know when a new device signs in: You get a message, so you hear it when somebody else has your password.
- Read what is new and fixed any time: It stays in Settings, Updates.

### Fixed
- Your history is safe when the clock of the server is wrong: Before, a wrong year could delete it.
- Porchlight comes back after a power cut in the middle of an update: Before, it could stay off.
- No false alarms after a restart: Your apps get 5 minutes to start.
- "Working again" comes only after a check: Before, it came too early when you changed an address.
- A press that did not work says why: Before, buttons like "Pause" or "Remove" could just do nothing.
- Two Porchlights cannot use the same folder: Before, they could mix up each other's history.
- A rare crash is gone: Before, Porchlight could restart while it checked your server.
- Long histories open faster: Five years of graphs start in half a second.

## v1.17
- Know before a drive dies: Porchlight asks your drives once a day how they are, and tells you when one gets worse.
- See the health of each drive: Broken places, how much of its life is used and more. Open a drive on the page of its server.
- Turn it on with one command: Run the command of the script once more on each server, in its settings.
- Watch a NAS too: The script now stays after a restart on TrueNAS, Unraid and QNAP. It should work there, but it is not tried yet.

## v1.16
- Answer a problem right in Telegram: "I know" stops the messages, and "Remind me" sends one more when you want it.
- Get a reminder for slow things too: A full disk or an old backup can come back in a week, also from your Overview.
- Take a drive off the list from your phone: Press "I took it out" under the message.
- See which day it was: Messages about a long night say the day too.

## v1.15.1
- Open one setting at a time: Password and backup and Messages show only what you opened, with a way back.
- Choose the day and time of your backup: Like every Monday at 3 AM, in Settings, Password and backup.
- See the password you type: Press "Show" in the box, so a typing mistake does not lock you out.
- Know before a backup gets too big: Your Overview tells you, and a good password is enough to send one.

## v1.15
- Get a backup every week by itself: Porchlight sends the locked file to your Telegram, email or Discord. Turn it on in Settings, Password and backup.
- Finish a move to a new server: One page shows who still sends to the old one, and each line goes away when it works.
- Try a backup without surprises: A second Porchlight sends no messages while you only try it.
- Hear when your last backup is old: One quiet line on your Overview after 30 days.

## v1.14.3
- Get the newest version in one press: Porchlight looks again when you open Updates.
- Get one message about an update: It changes when another version comes before you update.

## v1.14.2
- Undo a restore: Porchlight keeps what you had for 7 days, in Settings, Password and backup.
- Move to a new server in your own time: Containers that are not there yet keep their history.
- Look first after a restore: Messages wait for you, or for one hour.

## v1.14.1
- Know that a restore worked: Your Overview says that everything is back, and from which backup.
- See what is in a backup before it replaces anything: Porchlight checks the file and its password first.
- Choose a password that is hard to guess: You see how strong it is while you type.
- Save more than one backup a day: Each file has its time in its name.

## v1.14
- Get everything back after a broken disk, or move to a new server: Save one locked file in Settings, Password and backup. A new Porchlight opens it on its first page.
- See how high a line is on your Overview: The graphs there now have numbers and times at the side.
- Updates do not blink any more: You see it from the next update on.

## v1.13
- Put any graph on your Overview with one press: Every graph has the button "Show on Overview", in Graphs and on the page of each server or website.

## v1.12.1
- Updates go through the first time: Sometimes the page said that an update did not work, although it did.

## v1.12
- Hear about it when a Docker container stops: Or when it restarts again and again. Choose which ones to watch in Add, Docker containers.
- Never lose a website because nobody renewed its name: You get a message 21 days before a domain ends, then 7, then 1.
- See the server where Porchlight runs: Its CPU, memory and disk need no script any more. It is offered in Add, Docker containers.
- A new Porchlight is ready by itself: Right after the install, it finds and watches everything that runs on that server.

## v1.11.2
- See what an update is doing: The page shows each step, and says when it is done.
- One message for one update: "Is ready" in Telegram, Discord or ntfy changes to "is updated", without a new message.
- The pin of a graph says what it does: "Pin" puts the graph on your Overview, and "Pinned" shows that it is there.

## v1.11.1
- Pin a graph with one press: The pin beside its settings icon puts it on the Overview, and takes it off again.
- Your own numbers have no yellow warning: Small text says what the normal number is. Type that one to go back to it.

## v1.11
- Update with one click: Press "Update now", or let Porchlight do it at night. If a new version doesn't work, the old one comes back.
- You can't miss an update any more: "Update ready" shows at the settings icon, on every page.
- The arrows at a number follow every press: Before, fast presses got lost.

## v1.10
- See your favorite graphs first: Open a saved graph and press the pin beside its settings icon. It then shows above your servers.

## v1.9.1
- Back goes where you came from: It sometimes went to the wrong page. Now the page before opens just as you left it.

## v1.9
- Get messages where you already are: Use Discord, ntfy or email, beside Telegram. It is in Settings, Messages.
- Hear about new versions: Porchlight looks once a day and tells you. You can turn it off in Settings, Updates.
- A calmer Overview: When something is down, one box says what and since when.
