#!/bin/sh


sudo chmod 755 /
cd $HOME/
sudo apt update
sudo apt-get install -y build-essential git-core libzmq3-dev wget curl

curl -fsSL https://get.docker.com -o get-docker.sh
sudo sh get-docker.sh
sudo apt-get install docker-compose
sudo addgroup docker
sudo adduser vagrant docker

sudo apt-get install git-lfs
git lfs install
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh
source "$HOME/.cargo/env"

# install-dev.sh installs uv and the Python version in pants.toml for the current user.
git clone https://github.com/lablup/backend.ai bai-dev
cd bai-dev
./scripts/install-dev.sh

sudo apt-get -y install ceph-fuse
sudo apt-get -y install attr

sudo mkdir /mnt/vfroot/ceph-fuse/ -p
sudo ceph-fuse -n client.admin --keyring=/etc/ceph/ceph.client.admin.keyring  -m ceph-server-1 /mnt/vfroot/ceph-fuse/ &
./py -m ai.backend.storage.server &
exit
