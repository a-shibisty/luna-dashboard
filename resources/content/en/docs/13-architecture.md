---
title: How Luna is built
description: The layers of Luna: the apps people use, the dashboard, the services with an API, the services behind them, and what they all stand on.
---
Luna is not one program. It is layers, and each layer talks only to the one below it.

![The layers of Luna, from the apps people use down to the database](/assets/site/architecture.en.svg)

## 1. Who works with Luna

- **The dashboard** — this web panel: projects, pages, files, forms, scripts, messages, the vault.
- **Luna Studio** — the editor on your computer: a site as a folder, exports to React, Vue, Angular, Svelte and a desktop app, and tools for Claude. See [Luna Studio](/docs/luna-studio).
- **Luna Admin** — a desktop app for whoever runs a Luna: accounts, projects, limits.
- **Luna App** — the panel as an app (Flutter) for the desktop and the phone.
- **Your sites and apps** — they call the services below with the project's API keys.

## 2. The way in

One web server stands in front: every service has its own address (`dashboard.`, `auth.`, `pages.`, `files.`, `forms.`, `hooks.`). The mail server has its own ports.

## 3. The dashboard

It knows who you are and what you may do: accounts, projects, API keys, members, roles and teams. Every click and every call of Luna Studio, Luna Admin or Luna App passes here first and only then goes to a service.

## 4. Services with an API of their own

Your code reaches them directly with `X-API-Key`:

| Service | Keeps |
|---|---|
| luna-auth | the users of your sites and their data |
| luna-pages | the site: designs, pages, content, SEO |
| luna-files | files and folders |
| luna-forms | forms and submissions |
| luna-scripts | scripts; from outside only its webhooks are reachable |

## 5. Services behind them

No address on the internet leads here; only other Luna services call them:

- **luna-vault** — secrets, which services use by name;
- **luna-jobs** — the queue and the schedules of runs;
- **luna-sandbox** — runs a script's JavaScript, isolated and with a time limit;
- **the mail server** — the projects' mailboxes;
- shared parts: the check of API keys and the reliable delivery of events between services.

## 6. Foundation

Every service has **its own database** (PostgreSQL); files lie on a disk or in S3 storage; the services are built from the same Go packages and run in Docker — on one machine with Compose, or in Kubernetes.

## Why it matters to you

- A key with the scope `files:read` can read files and nothing else: each service checks its own scopes.
- One service being down does not take the others with it: events wait and are delivered later.
- What must stay secret lives two layers below anything the internet can reach.
