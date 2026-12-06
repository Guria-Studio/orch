---
id: 20261205-never-write-under-ssh-or-store-ssh-secrets
title: Never write under ~/.ssh or store SSH secrets
kind: rule
area:
    - desktop/**
    - internal/**
tags:
    - security
    - ssh
    - remote
source: operator
created: "2026-12-05"
---

The remote workspace uses the users SSH setup as it is: ~/.ssh/config, the ssh-agent and known_hosts are read, never written; no key, passphrase or password is stored by orch, sent to the page or logged. Host-key prompts and passphrase entry stay with the user (the system ssh or the agent), and an unknown host is refused with a coded message, not auto-accepted.
