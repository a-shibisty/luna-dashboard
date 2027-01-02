---
title: Scripting
description: Flows drawn in the dashboard: a trigger starts a script, its steps pass data on — requests, Luna's data, files, mail, JavaScript.
---
A **script** is what happens by itself: a form is sent and a letter goes out, a file appears and a record is made, every morning a report is built. You draw it in **Scripting**: a **trigger** at the start, then **nodes** wired one after another. Every wire carries a list of **items** (objects); a node takes items and passes items on.

![The scripts of a project: what starts each one, its state and its last run](/assets/site/shot-scripts.en.webp)

## Draw a script

1. **Scripting → New script**, choose the project and a name. The editor opens.
2. Drag a trigger from the left, then the nodes, and wire them. Click a node to see its settings on the right.
3. A setting takes a value or an **expression** in double braces: `{{item.email}}`, `{{item.total | round}}`, `{{now}}`.
4. **Test run** runs the draft at once and shows, for every step, the items that came in and went out, its log and its error.
5. **Activate** publishes the draft as a version: from now on its triggers start it. **Pause** stops them; **Versions** goes back to an earlier one.

![The editor: the palette, the flow, and the settings of the selected node](/assets/site/shot-script.en.webp)

## What starts a script

| Trigger | Starts when |
|---|---|
| Webhook | an address of the script is called (`POST`, `GET` or any); it can answer from a "Respond to webhook" node and check an HMAC signature |
| Luna event | a form was submitted, a user signed up or logged in, a file was added, a page was published — all, or only one form, folder, page or template |
| Schedule | by the clock: five cron fields and a time zone |
| A letter came | a letter came to the project's address (optionally only to `name+tag@…`) |
| A run failed | another script's run failed for good |
| Called by another script, Manual | "Run another script" calls it, or you press the button |

## The nodes

- **Flow**: If, Filter, Switch, Merge, Wait (for a time, until a date, until the run's link is opened), Run another script, Stop.
- **Data**: edit and rename fields, split out, aggregate, sort, limit, remove duplicates, date and time, Summarize, Crypto, HTML, XML, Markdown, CSV, archives.
- **Network**: HTTP request (tries again when a service is busy; takes a list page after page), GraphQL, Read a feed, Respond to webhook, Send email.
- **Luna**: users and their data, forms and submissions, content entries, pages, files — of the script's own project. The "find" nodes take conditions and an order.
- **Files**: make a text file, read one, save it to the project's Files.
- **Code**: JavaScript in a sandbox with a time limit.

## Secrets without showing them

A key or a password a script needs is kept in the [Vault](/docs/vault). Its owner allows scripts to use it; in "HTTP request" and "GraphQL" you then pick it by name under **Sign in with a secret of the Vault**. The value is put into the request when it is sent, goes only to the address the secret is for, and is blanked out of the run's record. People who build the script never see it.

## Runs and the queue

Every run is kept with its steps: **Runs** on the script's page, with filters. Runs wait their turn in **My queue**; a failed one can be run again, a waiting one canceled. A script has a time limit and a number of attempts (the gear button).

## Limits worth knowing

- A chain of scripts that start each other stops at the third level.
- "Send email" sends at most 100 letters a run, from the project's own mailbox.
- An HTTP request reaches public addresses only.
