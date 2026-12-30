# Security

Did you find a hole in Porchlight? Please do not write it in public first. Press "Report a vulnerability" under [Security](https://github.com/dhanmina/porchlight/security/advisories/new) on GitHub, and only we can read it.

Good to have in it: the version, what you did, and what a stranger could do with it.

## Which versions get fixes

Only the newest one. An update takes one press, in Settings, Updates.

## What Porchlight does for you

- The page needs a password. It is saved so that nobody can read it back, and only eight tries a minute are allowed. You can also let it ask for a code from your phone.
- The page that you share has names and whether they work, and nothing else. It has one small script that keeps it fresh, and the page for a wrong link has the same one. It is always the same text, and the browser runs nothing else there. Nobody can guess its link.
- The part that can talk to Docker has no page and no network. It can only update Porchlight and look at containers.
- Backups are locked with your password.
- Porchlight asks the internet only to see if it works, for what you add, for the messages that you connect, for new versions, and for the day when your domain ends. It sends nothing about you to us.

On a server that everybody can reach, use https, and read "On the internet" in the [README](README.md).
