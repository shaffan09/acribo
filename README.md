[![license](https://img.shields.io/badge/license-Apache%20V2-green)](./LICENSE)

<p align="center"><img src="version/appicon.png" width="100" /></p>

# Acribo

The cross-platform desktop editor for Typst. Unlock the power of Typst with Acribo. Get the professional power of LaTeX with a modern, intuitive editor designed for seamless typesetting and development.

Acribo is written in [Go](https://go.dev/) and uses [Gio](https://gioui.org/) for the UI.

## Run

On Linux, install the [system dependencies of Gio](https://gioui.org/doc/install/linux) first.

```sh
git clone https://github.com/shaffan09/acribo.git
cd acribo
go run .
```

Acribo needs the Typst compiler `typst` and the language server `tinymist`. At the start, it offers to install the ones which are missing, together with [Harper](https://github.com/automattic/harper) for the grammar check. They are downloaded from GitHub, verified, and stored in the data folder of Acribo. *Install Components* in the command palette or *Settings > General* opens this dialog again.

You can also provide them yourself:
* Place the executables `typst` and `tinymist` (or `typst.exe` and `tinymist.exe`) in the root folder, or in a folder of the `PATH`.
* Or set custom executable paths for Typst and Tinymist in the settings.

A new user gets a short tour of the window. To see it again, use *Take the Tour* on the welcome page or *Show Tour* in the command palette.

### Grammar check

Spelling and grammar of English text in `.typ`, `.md` and `.txt` files is checked by [Harper](https://github.com/automattic/harper), which runs locally.
To enable it, install Harper at the first start or in *Settings > Grammar*, or provide the `harper-ls` executable in the same ways as `tinymist`.
Hover over an underlined word, or press `Ctrl+.` (`Cmd+.` on macOS) to see the suggestions.

### Formulas and symbols

*Insert or Edit Formula* (`Ctrl+Shift+M`, `Cmd+Shift+M` on macOS) opens the formula at the cursor, or a new one.
Click into the formula and fill in the boxes: `/` makes a fraction, `^` and `_` make superscripts and subscripts, and `Tab` moves to the next box.
Names like `alpha` or `sqrt` followed by a space become symbols and structures. All of them can also be found in the palette.
The Typst code of the formula is shown below it and can be edited too.

### Visual editor

Switch between the source code and the visual editor with the button above the document, or with `Ctrl+Alt+E` (`Cmd+Option+E` on macOS).
The visual editor shows headings, paragraphs, lists, links, formulas, tables, figures, images, quotes, code blocks and footnotes without their markup. Everything else, such as `#set` rules, is displayed as Typst code which can be edited in place.
Both edit the same text, and what you don't change stays exactly as it is.

- Type `/` to insert a heading, a table, an image and more, or use the *Insert* menu. A second toolbar shows what can be changed at the caret, such as the rows and columns of a table, the width of an image, or the caption.
- In a table, `Tab` and `Shift+Tab` go to the next and the previous cell, and `Tab` in the last cell adds a row. Drag to select several cells, for example to merge them. Drag the border of a column to change its width, or double-click it to fit the content. Cells copied from a spreadsheet are pasted into the cells of a table, or as a new table.
- `Ctrl+Enter` (`Cmd+Enter` on macOS) adds a paragraph after a table or a figure, and with `Shift` before it.
- Type `@` to refer to a heading, a figure, a formula or an entry of the bibliography. A missing label is added automatically. `Ctrl`-click (`Cmd`-click on macOS) a reference to go there.
- Move paragraphs, list items, figures and the rows and columns of a table with `Ctrl+Alt+Arrow` (`Cmd+Option+Arrow` on macOS), and duplicate them with `Ctrl+D` (`Cmd+D`).
- *Find and Replace* searches the displayed text, and keeps its format when it is replaced.
- Images from other folders are copied next to the document.
- *Edit Typst Code* shows the code of a table or a figure until the caret leaves it. Use it for what the toolbar doesn't offer, such as the colors of a table.

### References and citations

The *References* panel (`Ctrl+Shift+R`, `Cmd+Shift+R` on macOS) lists the books, articles and websites in the bibliography of the document. It shows which of them are cited, and finds problems such as unknown keys and missing fields. `Enter` cites the selected reference at the caret, and a double-click opens it.

- A `.bib` file opens as a list with a form. Switch to its BibTeX source like in a document. Both edit the same text and share the undo history. Hayagriva files (`.yml`) can be cited, but are only edited as source.
- *Insert or Edit Citation* (`Ctrl+Shift+C`, `Cmd+Shift+C` on macOS) works in the source and in the visual editor. Select one or more references, add a page, and choose how the citation is written. In the visual editor, citations are displayed with their author and year.
- Choose the style in the panel or at the list of references: APA, MLA, Chicago, Harvard, IEEE, Vancouver, Nature and more, or your own `.csl` file.
- Add a reference with the form, paste or import BibTeX, or look up a DOI, an arXiv number or an ISBN. Only the number is sent to doi.org, arxiv.org or openlibrary.org, and only when you press *Look Up*.
- Files which are synchronized with TPIX can't be changed in the form, as the next synchronization would replace the changes.
- The first citation adds the list of references to the document, and a `references.bib` file if the project has no bibliography.

### Templates

*New Project* shows the public Typst templates with their pictures. Search them, or choose a category such as thesis, paper or CV. No account is needed. The list and the pictures are loaded from packages.typst.org when the dialog is opened. Without a connection, the templates which were used before are shown.

### Word and Markdown

*Export Document* also writes Word (`.docx`) and Markdown (`.md`) files. Text, headings, tables, images, formulas, footnotes, citations and references are exported as they are in the finished document. The layout of the pages and the design of templates may not carry over, and drawings made with Typst code, such as CeTZ, are left out. Acribo tells you which parts are missing.

*Import Document* in the command palette turns a Word or Markdown file into a new Typst file, and puts its images into a folder next to it. Existing files are never overwritten, and the original is not changed.

Both use [Pandoc](https://pandoc.org), which is downloaded from GitHub (up to 47 MB) when you press *Install Pandoc* in the dialog. Your documents are converted on your computer. There is no download for Windows on ARM, install Pandoc yourself there.

### Replace in the project

*Replace in Project* (`Ctrl+Alt+F`, `Cmd+Option+F` on macOS) finds a text in all files, and shows every place with its new text. Deselect the ones you want to keep. The change of an open file can be undone in its editor, and a version of every file is kept before.

### Problems

The errors and warnings of the project are listed in the *Problems* panel (`Ctrl+Shift+J`, `Cmd+Shift+J` on macOS). Click one to go there. It also opens when you click *Compile error* in the status bar.

### Word count and goals

The status bar shows the number of words, in the source and in the visual editor. Only text is counted, and no code, formulas or comments. Click it, or use *Word Count and Goal* in the command palette, to see the words of the selection, of the section and of the whole document with all included files. Set a goal there to follow your progress. Goals are saved in the `.acribo` folder of the project.

### Version history

Acribo keeps older versions of the files you edit. *Show Version History* (`Ctrl+Shift+H`, `Cmd+Shift+H` on macOS), or the button above the text, lists them and shows what was changed.

- A version is added when a file is opened or closed, every few minutes while you write, and before a large part of the text is removed. *Restore* brings one back, and can be undone.
- *Save Version* keeps the current text with a name, such as *Sent to my supervisor*. Versions with a name are never removed. Of the others, one for each hour is kept after a day, and one for each day after a week.
- The versions are stored on this computer in the data folder of Acribo, and not in the project. They are no replacement for a backup.

### Comments and to-dos

Select some words, and use *Add Comment* (`Ctrl+Alt+M`, `Cmd+Option+M` on macOS). *Comments* in the sidebar (`Ctrl+Shift+K`, `Cmd+Shift+K` on macOS) lists the ones of the whole project, for example the remarks of your supervisor. Click one to go to its place, change it, or resolve it, which removes it from the document.

- A comment is saved in the document like `/* @note(name, date): text */`. Typst ignores it, so it is never a part of the PDF. The visual editor shows a small marker, which can be double-clicked.
- Comments which start with `TODO` or `FIXME` are listed too.
- The name is empty, unless you set one in *Settings > General*.

### Changes and commits

If the project is in a Git repository, *Changes* in the sidebar (`Ctrl+Shift+G`, `Cmd+Shift+G` on macOS) lists the files which were changed since the last commit. Click a file to see its differences. Select the files, describe what you changed, and press *Commit*. Open files are saved before.

- Only the selected files are committed, with all of their changes. Other files which you have staged stay staged.
- *Create Repository* starts with Git in a project which has no repository yet.
- Git has to be installed. Its settings are not changed, and nothing is uploaded: push, pull and merge with your usual tool.

### Layout and keyboard shortcuts

The file explorer can be moved to the left or right side of the window. The AI assistant can be docked at either side, or opened in a tab.
Change both in *Settings > General*, with the menus of the panels, or with the command palette.

| Command | macOS | Windows and Linux |
| --- | --- | --- |
| Search files and text | `Cmd+P` | `Ctrl+P` |
| Search text in the project | `Cmd+Shift+F` | `Ctrl+Shift+F` |
| Replace in the project | `Cmd+Option+F` | `Ctrl+Alt+F` |
| Show all commands | `Cmd+Shift+P`, `F1` | `Ctrl+Shift+P`, `F1` |
| Open a file or folder | `Cmd+O` | `Ctrl+O` |
| Version history | `Cmd+Shift+H` | `Ctrl+Shift+H` |
| Close the project | `Cmd+K` `F` | `Ctrl+K` `F` |
| New window | `Cmd+Shift+N` | `Ctrl+Shift+N` |
| Close the window | `Cmd+Shift+W` | `Ctrl+Shift+W` |
| File explorer | `Cmd+Shift+E` | `Ctrl+Shift+E` |
| Outline | `Cmd+Shift+O` | `Ctrl+Shift+O` |
| References | `Cmd+Shift+R` | `Ctrl+Shift+R` |
| Comments | `Cmd+Shift+K` | `Ctrl+Shift+K` |
| Changes | `Cmd+Shift+G` | `Ctrl+Shift+G` |
| Show or hide the sidebar | `Cmd+B` | `Ctrl+B` |
| AI assistant | `Cmd+L` | `Ctrl+L` |
| Preview | `Cmd+Shift+V` | `Ctrl+Shift+V` |
| Console | `Cmd+J` | `Ctrl+J` |
| Problems | `Cmd+Shift+J` | `Ctrl+Shift+J` |
| Settings | `Cmd+,` | `Ctrl+,` |
| Insert or edit a formula | `Cmd+Shift+M` | `Ctrl+Shift+M` |
| Insert or edit a citation | `Cmd+Shift+C` | `Ctrl+Shift+C` |
| Add a comment | `Cmd+Option+M` | `Ctrl+Alt+M` |
| Switch between source and visual editor | `Cmd+Option+E` | `Ctrl+Alt+E` |
| Bold, italic and underlined text in the visual editor | `Cmd+B`, `Cmd+I`, `Cmd+U` | `Ctrl+B`, `Ctrl+I`, `Ctrl+U` |

Each window has its own project. A project which is already open in another window is shown there.

All shortcuts can be changed in *Settings > Keyboard Shortcuts*. In the chat, press `Enter` to send a message and `Shift+Enter` to start a new line.

## Build

To build a binary release, you have to install and use the gogio tool, please
refer to [gio-cmd](https://git.sr.ht/~eliasnaur/gio-cmd) to learn more. Also CGO must be enabled to build it.

```sh
gogio -target macos -icon version/appicon.png -o Acribo.app .
```

The icon is drawn in `version/appicon.svg`. Render it to `version/appicon.png` with 1024×1024 pixels after changing it.

## Contribute

Please feel free to contribute by filing issues or creating pull requests.

## Coming from Typstify

Acribo is based on [Typstify](https://github.com/typstify/typstify). At the first start, it copies the settings and the recent projects of Typstify, and the first time a project is opened, its `.typstify` folder to `.acribo`. The original files are not changed.

## License

This project is distributed under the [Apache License, Version 2.0](https://www.apache.org/licenses/LICENSE-2.0), see [LICENSE](./LICENSE) for more information.
