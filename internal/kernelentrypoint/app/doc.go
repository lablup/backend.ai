// Package app assembles the kernel entrypoint. The contract is domain/kernelentrypoint.
//
// The process runs in two stages with the same pid:
//
//   - As root: it first checks each mounted directory, following no link at its path: the root
//     of a vfolder has the data gid and mode 2775, a user directory the user's uid and mode 0700.
//     At a mismatch it writes a termination message with the kind and the path and ends with 1.
//     Then it writes the user and the groups to /etc/passwd and /etc/group, makes
//     /home/work and the sudoers file, sources /opt/container/bootstrap.sh of the image, drops
//     to the user and executes itself again as `resident`. It never continues as root. It first
//     takes the variables of the user out of its own environment, and it follows no link below
//     the root directory when it writes.
//   - As the user: it runs the bootstrap script of the user and then opens the readiness port.
//     A script that fails is logged.
//
// Then the user stage runs the command of the kernel as a child: the startup command through
// `/bin/sh -c` in the home, else the command of the image without a shell in the working
// directory of the image. The child writes to the output of the container, and neither the
// command nor the variables are logged. A batch session and a replica end with the exit code of
// the command, 128 plus the number for one a signal ended, 126 or 127 for one that cannot be run
// or is not found, and 1 without a command. Other sessions stay running after it.
//
// The supervisor is the one place that waits for children, orphans included. It passes an end
// signal to them, and the process exits with 128 plus its number once they ended or after the stop
// timeout. A daemon of root that the script of the image left gets no signal of the user, so it
// takes the whole timeout.
package app
