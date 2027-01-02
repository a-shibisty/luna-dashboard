---
title: Messages
description: Every project has a mailbox: read and answer letters in the dashboard, send from scripts, start scripts when a letter comes.
---
Every project has an address of its own on Luna's mail server. **Messages** in the sidebar is its mailbox.

## Read and write

- The folders are the mailbox's: Inbox, Sent and the rest.
- **Write** opens a letter: to, subject, text. **Reply** and **Forward** are on a letter's page.
- A letter's HTML is shown as safe text.
- An attachment can be saved to the project's [Files](/docs/files) (into the folder *Mail*).

## Letters and scripts

- The node **Send email** sends from the project's address; the letters stay in *Sent*.
- The trigger **A letter came** starts a script for every new letter. With a tag, only letters to `address+tag@domain` start it: give each purpose its own tag.

See [Scripting](/docs/scripting).

## Who sees the mailbox

The owner of the project and the members whose role opens **Messages** (see [Sharing and teams](/docs/sharing-and-teams)). Sending needs the level *publish*.

> Sending to other mail servers needs the hosting to allow outgoing mail ports. If letters are accepted but do not arrive, ask your Luna's operator.
