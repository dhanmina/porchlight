# A new version

1. `NEWS.md` gets a section with everything that people can notice. New things first: "What you can do now: why it helps, and where it is." Then `### Fixed`: "How it is now: how it was."
2. `sh tools/format.sh`, `sh tools/check.sh`, `go vet ./...`, `go test -race ./...`
3. The programs in `tools/try`, all without a find.
4. One commit, then a tag like `v1.18`.
5. Push the branch and only this one tag, never all of them: `git push origin main v1.18`

GitHub tests it on a normal computer and on ARM, starts the finished image on both, and only then gives it the name `latest`. Then it copies the same image to Docker Hub, as `dhanmina/porchlight`. "Update now" never asks Docker Hub, so a version is out also when that copy fails. The copy needs two secrets in the repo, `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`, and without them there is none.

## Take back a bad version

Porchlight offers a version only when its image is there. So a bad one goes away like this:

1. On GitHub open the package `porchlight`, then its versions, and delete the bad one. From that moment nobody gets it any more.
   On Docker Hub open `dhanmina/porchlight`, then Tags, and delete it there too.
2. Delete its tag too: `git push origin :refs/tags/v1.18`. Then run the "Image" action of the version before it again, so that one gets the name `latest` in both places.
3. Fix it, and give the fix a higher number. Who already has the bad one gets it with one press.

## Go back to v1.19 or older by hand

Since v1.20 the history is in a smaller format, and older versions cannot read it. An update that fails goes back by itself. By hand:

1. Stop Porchlight.
2. In its data folder, delete `history.db`, `history.db-wal` and `history.db-shm`.
3. Rename `history-v1.db` to `history.db`. It is there for 7 days after the update.
4. Start the old version.

The time since the update is then missing in the graphs.

## Only new versions can be installed

After a version was good for a while, delete the images of the old ones in the same place. Keep the last two. Who already runs an old one keeps it, and can still update.
