# Task
Create a docker container bookmark manager. It should provide a web page that allows the user to manage their bookmarks. The web page should use port 8090 and use http no https. Make this a github repository. Use alpine linux as the base image. For the webpage choose the lightest framework that supports the styling criteria.

# Styling
- Nesting of bookmarks should be visually represented with indentation and/or lines connecting parent and child bookmarks. [Example](https://lh3.googleusercontent.com/FiixbMaK3IcFd-9umPVF-I7usdbph3Cz4Us8Jc_32hE_rvzIuJOtrKCVHTiC19gQOHOsMNHGOt50DJM0UGcZhpB_cVs=s1280-w1280-h800)
- I do not want any web page previews of the bookmarks. I want a simple list of bookmarks with the ability to click on them to open them in a new tab.
- Download and store favicon for each bookmark and display it next to the bookmark name. If a favicon is not available, display a default icon.
    - Store the favicon in structured folders matching that of the bookmark structure. If a bookmark moves or is renamed so should the stored favicon.
- Import and export of bookmarks should be done using a button in the top right of the web page
- Next to the import/export button there should be a button to add a new bookmark or folder. When clicked it should show a form to enter the name and url of the bookmark or name of the folder. The form should have a dropdown to select the parent folder for the new bookmark or folder. The form should have a save and cancel button.
- Top center of the page there should be a search box to filter the bookmarks by name. On page load focus should be on the search box. The search box should have a clear button to clear the search box and show all bookmarks again. The clear button should be an x and should be inside the search box on the right side. The search box should have a placeholder text of "Search bookmarks..."
- Right clicking a folder or bookmark should show a context menu with options to add, edit, delete, and move the bookmark or folder.
- Support importing background images for the web page. The background image should be stored in a folder and the user should be able to select the background image from preview page showing thumbnails of the backgrounds in the settings page. Support setting background opacity and deleting unwanted background. The settings page should be accessible from a button in the top right of the web page next to the import/export button. The settings page should have a save and cancel button. The settings page should also have an option to change the default icon for bookmarks without favicons.
- When no background is provided, the background should be a gradient from black to grey going from top left to bottom right. There should be an option in settings to choose a background color.
- In settings include an option to enable a background blur effect behind bookmarks and folder. This is seperate from the web page background and is it's own element. Allow choosing the blur amount and color. Make it a glass theme. The glass theme should have a blur effect behind the bookmarks and folders. The glass theme should have a color picker to choose the color of the glass. The glass theme should have an opacity slider to choose the opacity of the glass. The glass theme should have a save and cancel button. Allow setting the transparency of the this section.
- In the settings menu section out settings based on their function.
- If bookmarks and folders exceed the height of the page, the bookmarks and folders should be scrollable. The scroll bar should be hidden and only appear when scrolling. The scroll bar should be a thin black line.
- Settings should have a similar scrollbar as the bookmarks and folders section. The settings should be scrollable if they exceed the height of the page.
- Settings should have a solid background color with a slight opacity. The settings background should be a different color than the web page background. The settings background should have a slight blur effect behind it.
- Text for bookmarks and folders should be white by default, but there should be an option in settings to change the text color. The text color should be changeable for bookmarks and folders separately.
- Provide a set of choice for the book mark folder icons. Allow uploading a custom icon, but also provide a selection of default icons to choose from.
- Should allow dragging and dropping of bookmarks to reorder them.

# Priority Items
- Settings and bookmarks should be stored in a sqlite database. Images and icons should have their own folders. The database, icons, and background images should be in a bind mounted folder so that it can be backed up and restored easily.
- Left clicking a bookmark should open it in a new tab.
- Must support html import and export for bookmarks.
    - Needs to support chromium and firefox bookmarks html files for import and export.
- Must be a single container.
- should accept an environment variable for the host_url