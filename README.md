# Go Task Monitor portable pipeline checkpoint

This orphan-style metadata branch contains only a sanitized pipeline manifest.
It intentionally excludes local paths, runtime logs, model trajectories, credentials, cookies, and temporary artifacts.

Restore on another machine:

```bash
git clone --single-branch --branch pipeline-checkpoint https://github.com/chijiangmiao-source/go-0018.git checkpoint
node checkpoint/restore-portable-checkpoint.mjs ./restored-project
```

To restore directly into Go Task Monitor:

```bash
node scripts/import-pipeline-checkpoint.mjs https://github.com/chijiangmiao-source/go-0018.git
```

Job: pipeline-20260827080928-618e01d0
Project source: main@f42b6ff83abfa09fe961133df1f99ad43ceb103c
Bug baselines: 10
