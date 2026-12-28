# A new version

1. `NEWS.md` gets a section with everything that people can notice. New things first: "What you can do now: why it helps, and where it is." Then `### Fixed`: "How it is now: how it was."
2. `sh tools/format.sh`, `sh tools/check.sh`, `go vet ./...`, `go test -race ./...`
3. The programs in `tools/try`, all without a find.
4. One commit, then a tag like `v1.18`.
5. Push the branch and only this one tag, never all of them: `git push origin main v1.18`

GitHub tests it on a normal computer and on ARM, starts the finished image on both, and only then gives it the name `latest`.

## Take back a bad version

Porchlight offers a version only when its image is there. So a bad one goes away like this:

1. On GitHub open the package `porchlight`, then its versions, and delete the bad one. From that moment nobody gets it any more.
2. Delete its tag too: `git push origin :refs/tags/v1.18`. Then run the "Image" action of the version before it again, so that one gets the name `latest`.
3. Fix it, and give the fix a higher number. Who already has the bad one gets it with one press.

## Only new versions can be installed

After a version was good for a while, delete the images of the old ones in the same place. Keep the last two. Who already runs an old one keeps it, and can still update.
