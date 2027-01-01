#! /bin/bash

# No check runs on push. The file stays, executable, because installed hooks call it.
# It does not read stdin: what follows it in an installed hook, such as Git LFS, reads it.
exit 0
