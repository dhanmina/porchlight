# When something does not work

**No messages come.** Open Settings, Messages. "Working" stands beside each way that works. Press "Send a test". Nothing comes? The line under it says why. Also look if quiet hours or a pause are on.

**It says that something is down, but it works for me.** Porchlight looks from its own server, not from your device. Open the page of that thing, the first line says what Porchlight saw. A website that asks for a certificate or another address at home is often the reason.

**Something is down for a moment every night.** That is often a backup or an update. Open its settings and choose a longer time in "Tell me after it is down for".

**I forgot my password.** Run this on the server. It works while Porchlight runs, and signs out every device.

```
docker exec -it porchlight /porchlight password
```

It also turns off the code at sign-in, for when you lost your phone and your spare codes too.

**The code from my phone is wrong.** The clocks of your phone and your server must be the same. After a long time without power, a Raspberry Pi can have the wrong time. A spare code works also then.

**It says "Nobody can sign in right now".** The file with the passwords is gone. Your servers and history are still there. The same command as for a forgotten password makes a new one.

**The page does not open.** Look at what Porchlight says:

```
docker logs --tail 30 porchlight
```

**An update did not work.** The old version comes back by itself, with your data from before. Settings, Updates says what went wrong.

**Somebody helps me to find a mistake.** Settings, Updates, "Something wrong with Porchlight?" gives you a text without names, addresses or passwords. Read it first, then send it.
