#!/bin/bash
# Virtual ports: endpoint (10.77.0.2) -- enp2s0 [br-tap] enp3s0 -- router (10.77.0.1)
set -e
for i in 1 2 3 4; do ip link add enp${i}s0 type veth peer name far$i; done
ip netns add endpoint; ip netns add router
ip link set far2 netns endpoint; ip link set far3 netns router
ip netns exec endpoint ip addr add 10.77.0.2/24 dev far2; ip netns exec endpoint ip link set far2 up
ip netns exec router ip addr add 10.77.0.1/24 dev far3; ip netns exec router ip link set far3 up
ip link set enp1s0 up; ip link set far1 up; ip link set far4 up
ovs-vsctl --may-exist add-br br-tap -- set bridge br-tap datapath_type=netdev
