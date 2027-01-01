#! /bin/bash
# No checks. The file stays because installed .git/hooks/pre-push files run it.
# It must not read stdin: a command after it in the hook (Git LFS) reads it.
exit 0
