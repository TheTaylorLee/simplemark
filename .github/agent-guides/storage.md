# Storage, authentication and backup

- `/data` is the persistent bind-mounted directory. BadgerDB is stored in
  `/data/badger`; favicon, custom icon, search-site icon, and background assets
  are stored in their respective subdirectories. Themed service icons are
  cached in `/data/widget-icons`.
- New and previously unauthenticated instances require setup; authenticated
  upgrades keep their login and encrypt legacy widget credentials on login.
- The BadgerDB viewer/editor is a dedicated `/db` page linked from the bottom
  of **Settings → General**. Keep raw entry edits synchronized with the
  in-memory store and reject mutations that make application records unreadable;
  reject invalid bookmark trees in raw edits and restores; authentication and
  widget records are read-only.
- Full ZIP backup and restore lives in `backend/backup.go` and **Settings →
  General**. Preserve the format and compatibility requirements in the root
  agent guide.
