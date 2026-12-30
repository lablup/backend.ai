// Package app assembles the kernel entrypoint. The contract is domain/kernelentrypoint.
//
// The process runs in two stages with the same pid:
//
//   - As root: it writes the user and the groups to /etc/passwd and /etc/group, makes
//     /home/work and the sudoers file, sources /opt/container/bootstrap.sh of the image, drops
//     to the user and executes itself again as `resident`. It never continues as root.
//   - As the user: it runs the bootstrap script of the user and then opens the readiness port.
//     A script that fails is logged.
//
// The supervisor is the one place that waits for children, orphans included. It passes an end
// signal to them, and the process exits with 128 plus its number once they ended.
package app
