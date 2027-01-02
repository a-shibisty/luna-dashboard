---
title: Vault
description: Keys, tokens and passwords of a project, encrypted. Only the owner sees them; scripts use them by name.
---
The **Vault** keeps what must not leak: API keys of other services, logins, connection strings. It is opened by a **passphrase** that is not your login password, and it locks again by itself.

## Set it up

1. **Vault** in the sidebar → set a passphrase (12 characters or more). Keep the **recovery code** it shows: it is the only way back if you forget the passphrase.
2. **New vault**: choose the project, a name and the kind.
   - **Sealed** — only your passphrase opens it. For logins people use. Luna's services never read it.
   - **Server** — encrypted with Luna's key, so services you allow can use a secret. You still need the passphrase to see it.
3. **New secret**: a name, a kind (login, API key, connection, SSH key, note), an address, and its fields. A field marked *secret* is hidden until you press **Show**, and hides again after 30 seconds. Every view is in the vault's log.

## Nobody else reads it

A vault is its owner's. Members of the project, whatever their role, do not see it. What they can get is the **use** of a secret.

## Let scripts use a secret

On a secret's page, **Use in scripts → Let scripts use it**. From then on the people who build the project's scripts pick the secret **by its name** in a request node. They never see the value:

- the value is taken when the request is sent and is nowhere in the script;
- it goes **only to the address the secret is for** (its *Address*), over https;
- it is blanked out of what a run keeps, even if the service sends it back;
- every use is in the vault's log, with the run that asked.

Changing the address takes the secret back from scripts: allow it again for the new address. Only secrets of a **server** vault with an `https://…` address can be used this way.

![A secret's page: its fields stay hidden, and scripts may use it only in requests to its own address](/assets/site/shot-vault.en.webp)

## Good to know

- The passphrase locks after five wrong tries for 15 minutes.
- Logging out locks the vault.
- A project that has vaults cannot be handed to another owner: the vaults are the owner's own.
