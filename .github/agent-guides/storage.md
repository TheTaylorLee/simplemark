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
- Keep the 64 MiB value log target compatible with backup values and retain
  the default memtable size for restore transactions. Compact level zero on clean shutdown. At startup
  and every 15 minutes, try
  up to five value log rewrites at a 0.5 discard ratio, yielding to backup
  and restore. Stop maintenance before closing Badger.
- The database viewer reports allocated and apparent bytes for regular files
  in the Badger directory. Keep entry browsing available if measurement fails.
