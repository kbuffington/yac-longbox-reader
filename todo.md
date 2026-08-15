# To-do List

These are items that we need to implement for longbox-reader. They are prioritized in order and should be picked off from top and working down. Check items that are completed as you go. Unless otherwise stated in the Todo item, or in chat, I will do all final reviews, so get everything working and leave it uncommitted and await approval before advancing to the next item.

## Items

- [x] The top black settings bar in readings mode should have a single 1px gray line at the bottom to delineate it from content and background below.
- [x] Replace "Library" with the friendly name of the Library we specified in the settings menu
- [x] Refactor `library.New`/`newView`'s ever-growing positional parameter list into an Options struct.
- [x] Refactor `reader.New`/`newView`'s ever-growing positional parameter list into an Options struct.
- [x] Add a way to store multiple libraries in our config. This means that the library settings will need a new display list for libraries and the ability to add, rename, delete (only from this app) multiple libraries. For now we can just select the active library here.
- [x] When in Reading mode, When we display/hide the settings/progress bars, the should slide in and out of view. 400ms should be the delay time to start.
- [x] When browsing for libraries, right now we require the user to open a hidden .yacreaderlibrary folder which contains the .ydb file. It would be great if a user could just open the parent folder and we checked to see if the .yacreaderlibrary folder and child library file exists. If it does, allow adding it (and store the path to the actual library.ydb) not the parent path, otherwise reject.
- [ ] Add a new entry to the breadcrumbs that appears before the first library entry. This will be how users select the Library that they want to open. Unclear if this should be a dropdown enumerating the available libraries, or if we should create a new grid view showing the libraries. Regardless the item that appears to the left of the first breadcrumb entry should be IconNameStorage for now. When in the root of another library, backspace should not take you up to the Library selection view unless we decide this should get it's own gridview.
- [ ] When in reading mode, the circular progress bar should be hidden when the full progress bar at the bottom is shown, and reappear when settings/progress is dismissed.
