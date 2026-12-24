---
title: Configuration
description: How to customize your Axen installation.
---

Axen allows you to customize its behavior and add new agent targets using its global configuration file.

## `config.json`

The global configuration file is located at `~/.axen/config.json`.

You can use it to override default target paths, add custom AI agent targets, or adjust update preferences.

### Example Configuration

```json
{
  "targets": {
    "my-new-agent": "~/.config/my-new-agent/skills/"
  },
  "check_for_updates": true,
  "default_update_policy": "daily"
}
```
