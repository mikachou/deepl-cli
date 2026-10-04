# DeepL CLI

## Overview

DeepL CLI is a command-line interface for the DeepL API. Type a sentence in your terminal and its translation appears right below.

## Requirements

- Go 1.24 or higher
- A DeepL API key (free or pro). You can get one at [https://www.deepl.com/pro-api](https://www.deepl.com/pro-api).

## Install

```bash
git clone <repo>
cd deepl-cli
go install
```

Ensure that `$HOME/go/bin` is in your `$PATH` environment variable to launch the program.

## Usage

Launch the application from a terminal:

```
deepl-cli
```

First, set your API key (keys ending with `:fx` automatically use the free API endpoint):

```
.set api_key <your_api_key>
```

Then choose the source and target languages, e.g. French to German:

```
.lang fr de
```

Now type any sentence to translate it:

```
fr de >>> Bonjour, comment allez-vous ?
Hallo, wie geht es Ihnen?
```

Use the up/down arrows to recall previous entries, or Ctrl+R to search the history (case-insensitive).

### Commands

- `.help`: Show the help message.
- `.quit`: Exit the program (Ctrl+D works too).
- `.lang`: Show the current and available languages.
- `.lang <source> <target>`: Set source and target languages (e.g. `.lang fr de`).
- `.lang <target>`: Set the target language, the source language is auto-detected.
- `.set`: Show current settings.
- `.set <var> <value>`: Set a configuration variable.

Some target languages require a variant: use `en-gb` / `en-us` or `pt-pt` / `pt-br`.

## Configuration

The configuration file is located at `~/.config/deepl-cli/config.toml` and the command history at `~/.local/share/deepl-cli/cmd_history.txt`.

The following variables can be configured with `.set`:

- `api_key`: Your DeepL API key.
- `formality`: `default`, `more`, `less`, `prefer_more` or `prefer_less`. Default is `default`.
- `cmd_history_limit`: The maximum number of commands to store in the history. Default is 100.

The selected languages are also saved, so they are restored at the next launch.
