# FAQ

## Windows says "Windows protected your PC"

Longbox Reader isn't code-signed (signing certificates cost money). Click **More info**, then **Run anyway**.

## Do I need YACReaderLibrary?

Yes. Longbox Reader is a reader on top of a [YACReaderLibrary](https://www.yacreader.com/) library: YACReaderLibrary scans your folders, indexes comics and makes covers; Longbox Reader reads that data. Keep YACReaderLibrary around to pick up new comics.

## Does it change my comic files?

No. The only thing it writes to YACReaderLibrary's library is reading progress: current page, read/unread, opened, and last-opened time.

## It says the library is busy or locked

YACReaderLibrary is rescanning or repairing the library. Your progress is saved locally and written back once YACReaderLibrary finishes.

## Which formats are supported?

`.cbz` (zip), `.cbr` (RAR), `.cb7` (7-Zip), `.cbt` (tar) and `.pdf`. Files are recognized by their content, so a mislabeled `.cbr` that's really a zip still opens.

## Why does it use so much memory?

Speed and image quality come first. Pages are decoded at full display size and cached ahead of where you're reading. Expect roughly 100 MB while browsing and 300–500 MB while reading, depending on page resolution and screen size.

## Is there a Mac or Linux version?

Not yet. It's Windows-only for now.

## Where are my settings stored?

- Settings and local reading progress: `%APPDATA%\longbox-reader\`
- Folder backdrop cache: `%LOCALAPPDATA%\longbox-reader\backdrops\` (safe to delete)

## How do I report a bug?

Open an issue on [GitHub](https://github.com/kbuffington/yac-longbox-reader/issues).
