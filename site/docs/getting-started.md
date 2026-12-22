# Getting started

## 1. Set up YACReaderLibrary

Longbox Reader doesn't scan or index comics itself. It reads the library that [YACReaderLibrary](https://www.yacreader.com/) builds.

1. Install YACReaderLibrary.
2. Create a library pointing at your comics folder and let it finish scanning.

YACReaderLibrary stores its data in a hidden `.yacreaderlibrary` folder inside your comics folder. That's what Longbox Reader opens.

## 2. Download and run

1. Download the latest zip from the [Releases page](https://github.com/kbuffington/yac-longbox-reader/releases/latest).
2. Unzip it anywhere (for example `C:\Apps\Longbox Reader`).
3. Run `longbox-reader.exe`. There's no installer.

!!! note "Windows protected your PC"
    The app isn't code-signed, so Windows SmartScreen may warn you the first time you run it. Click **More info**, then **Run anyway**. This only happens once per download.

## 3. Pick your library

On first launch the **Settings** dialog opens. Click **Add Library**, choose your comics folder (the one YACReaderLibrary manages), give it a name if you like, and click **Save**.

You can add more libraries later from the same dialog (the gear icon in the Library view) and switch between them with the library button at the left of the breadcrumb.

## 4. Optional: open comics from Explorer

Longbox Reader registers itself under **Open with** for `.cbz`, `.cbr` and `.pdf` files. To make it the default:

1. Right-click a comic in Explorer and choose **Open with > Choose another app**.
2. Pick **Longbox Reader**, tick **Always use this app**, and click **OK**.

Double-clicking a comic then opens it in Longbox Reader. If the comic is in one of your libraries, the Library jumps to its folder first. Only one copy of the app runs: opening another comic reuses the open window.

## How reading progress works

Your current page and read/unread status are saved locally as you read, then written back to YACReaderLibrary's library when you close a comic, mark something read or unread, or reach the last page. YACReaderLibrary and its mobile sync see the same progress.

Longbox Reader only ever changes those progress fields. It never modifies your comic files.
