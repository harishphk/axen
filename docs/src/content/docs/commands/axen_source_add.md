---
title: axen source add
description: Reference for axen source add
---

## axen source add

Add a new source (GitHub repo or local path)

```
axen source add <source> [flags]
```

### Options

```
  -h, --help                   help for add
  -i, --install                Install all skills immediately after adding the source
  -n, --name string            Custom name for the source namespace
      --no-install             Register the source without installing any skills
  -u, --update-policy string   Set the auto-update policy (daily, weekly, manual) (default "daily")
```

### Options inherited from parent commands

```
      --no-color   Disable colored output
  -v, --verbose    Enable verbose/debug logging
```

### SEE ALSO

* [axen source](/commands/axen_source/)	 - Manage skill sources (add, remove, list)

