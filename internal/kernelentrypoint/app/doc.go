// Package app assembles the kernel entrypoint. The contract is domain/kernelentrypoint.
//
// The process runs in two stages with the same pid:
//
//   - As root: it first checks each mounted directory, following no link at its path: the root
//     of a vfolder has the data gid and mode 2775, a user directory the user's uid and mode 0700.
//     At a mismatch it writes a termination message with the kind and the path and ends with 1.
//     Then it writes the user and the groups to /etc/passwd and /etc/group, makes
//     /home/work and the sudoers file, sources /opt/container/bootstrap.sh of the image, gives
//     its standard streams to the user, so that a command can open /dev/stderr, drops to the
//     user and executes itself again as `resident`. It never continues as root. It first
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
// The root stage fails when a folder of BACKENDAI_MOUNTS is at /run or at the socket directory
// below it, so that it changes the owner and the mode of no shared directory. It keeps a mount
// there that the list does not hold, such as a VOLUME /run of the image; a shared directory the
// cluster mounts there on its own is not told apart.
//
// Before the readiness port the user stage opens the app socket, in a directory the root stage
// gave to the user. `app list`, `app start <name>` and `app stop <name>` drop to the user before
// they connect to it. An app is a child that writes to the output of the container, and it runs
// with BACKENDAI_APP_PROCESS=<name>, which its own children inherit. A start succeeds once the
// port of the app is open, and one that comes while the app starts waits for the same result. A
// start fails when the process ends first or the port does not open within 30 seconds. A stop
// ends the process group of the app and every process with its variable, by SIGTERM and after 10
// seconds by SIGKILL. The app of a preopen port has no process. An app the entrypoint cannot start, whose port is
// open already, counts as served by the user.
//
// The built-in app ttyd is the binary next to the entrypoint, also when the image has a service
// definition of the name. Every other app is started by its service definition in the image
// (package servicedef). Its prepare actions run in the user stage, so as the user, in the home,
// with the environment of the kernel and the marker of the app; the arguments and the variables
// of the request do not reach them. As in main, a command of an action that ends with a status
// other than 0 does not fail the start, and write_file overwrites the file also with append. The
// 30 seconds of a start cover the prepare actions.
//
// A command is found in the PATH of the environment it gets. write_file fails on what is no
// regular file. The first 1 MiB of each output of a command of an action is kept; the rest, and
// what a process the command leaves behind writes later, is read and dropped until the kernel
// ends.
//
// The supervisor is the one place that waits for children, orphans included. It passes an end
// signal to them, and the process exits with 128 plus its number once they ended or after the stop
// timeout. A daemon of root that the script of the image left gets no signal of the user, so it
// takes the whole timeout.
package app
