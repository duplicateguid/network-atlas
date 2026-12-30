---
title: "Decision records"
description: "The design decisions behind stored devices, tiered discovery, probes and AI enrichment, and what was rejected"
icon: "gavel"
weight: 500
layout: "adr-list"
# Every record takes its date from here unless it sets its own.
cascade:
  date: 2026-12-29
---

Each record states one decision, the alternatives that were rejected and what follows from it. These records were written before the work they describe, so they say what was decided, not what the current release does. For current behaviour, read the [reference](../reference/_index.md).

An **Accepted** record is settled. A **Proposed** record is the working choice, still open to objection. When a decision changes, add a new record and keep the old one: set its `status` to `Superseded` and its `superseded_by` to the new record's file name without `.md`. Both go under `params` in the front matter. The list then shows the old record under the new one.
