---
description: "How Kukeon networking works: one CNI network, Linux bridge and IP range per space, hashed bridge names, cell network namespaces, DNS in cells and inspection."
---

# Networking (CNI)

Kukeon uses the reference [CNI](https://github.com/containernetworking/cni) plugins to give each space a network. There is nothing magic happening; Kukeon writes a conflist to disk and then invokes the CNI plugins the normal way when a cell's network namespace is set up.

## The shape of a space network

One space → one CNI network → one Linux bridge → one IP range.

Concretely, when you create a space:

- Kukeon writes a CNI conflist at `/opt/kukeon/data/<realm>/<space>/_network.conflist` (path configurable via `spec.cniConfigPath`). Its CNI network name is `<realm>_<space>`; no realm or space name can contain `_`, so the name is unique across realms.
- The conflist references the `bridge` plugin with a bridge name derived from the space (see below).
- The `host-local` plugin is used for IPAM.
- On first cell creation, the kernel bridge appears on the host as a regular `ip link show` interface.

For the out-of-the-box `main/default` space, the bridge sits on `10.88.0.0/16`.

## Bridge names and the 15-character limit

Linux interface names have a hard 15-character limit (`IFNAMSIZ - 1 = 15`), and a name built from the realm and space could blow past it on long names. Kukeon instead names every bridge `k-` plus the first 13 hex digits of the SHA-256 of the network name `<realm>_<space>`:

```
k-3200b4ac8f9c1          # realm default, space default: always 15 chars
```

The same `(realm, space)` pair always produces the same bridge name, and the `k-` prefix lets the firewall match every kukeon bridge with `k-+`. The CNI conflist records the bridge name, and a conflist whose bridge differs from the current scheme is rewritten on the next reconcile.

### Recovering from a stale conflist

Older Kukeon versions computed bridge names without the safe-truncation rule. If you upgrade with a stale conflist on disk, the next `kuke init` or cell creation can fail with:

```
failed to attach ... to network: plugin type="bridge" failed (add):
failed to create bridge "kuke-...-...": could not add "...":
numerical result out of range
```

`numerical result out of range` is the kernel's `ERANGE` for "this interface name is too long." Fix:

```bash
sudo kuke init --force-regenerate-cni
```

That flag rewrites every space's conflist with the current naming scheme.

See [Troubleshooting](../guides/troubleshooting.md#kuke-init-fails-with-numerical-result-out-of-range).

## Cell-level networking

Inside a cell, only the root container has a network namespace — every other container joins it. So:

- Each cell has exactly one IP on the space's bridge.
- `localhost` inside any container in the cell reaches every port bound by any container in the cell.
- Two cells in the same space can reach each other at the IP layer.
- A cell reaches a cell in another space when its own space's [egress policy](../manifests/space.md#specnetworkegress-object-optional) admits the destination. A space with no policy admits everything; a `default: deny` space needs a `cidr` rule for the other space's subnet.

## DNS inside cells

kukeon renders each cell's `/etc/resolv.conf` and bind-mounts it read-only into every container of the cell, so a cell resolves names even when its image ships no resolver file. The file lives in the cell's metadata directory (`_etc-resolv.conf`) and is removed with the cell.

- **Nameservers.** The host's, read from `/etc/resolv.conf` and then `/run/systemd/resolve/resolv.conf`; the first file that has a usable nameserver wins. A cell reaches neither loopback nor IPv6 addresses, so only non-loopback IPv4 nameservers are kept. On a systemd-resolved host, whose `/etc/resolv.conf` lists only the `127.0.0.53` stub, the systemd file supplies the real upstream.
- **Search domains.** From the same file as the nameservers.
- **Options.** None. The stub's options do not apply to an upstream resolver.
- **Fallback.** With no usable nameserver, the file lists `1.1.1.1` and `8.8.8.8` and kukeond logs one WARN naming the files it read.

The `dns` block of the server configuration overrides the nameservers, the search domains and the fallback for every cell; see [kukeond](../cli/kukeond.md#dns-dns-block). The file is rewritten when the cell is created or started, not on the reconcile loop. A container opts out by declaring its own volume at `/etc/resolv.conf`; see [Container manifest](../manifests/container.md#managed-etcresolvconf).

## Inspecting network state

```bash
# List kukeon bridges (k-<13 hex>)
ip link show type bridge | grep ' k-'

# Show the conflist for a space (CNI network main_default)
sudo cat /opt/kukeon/data/main/default/_network.conflist

# Find the pid of a cell's root container (from containerd) and peek into its netns
ROOT_PID=$(sudo ctr -n main.kukeon.io tasks ls | awk '/<space>_<stack>_<cell>_root/ {print $2}')
sudo nsenter -t "${ROOT_PID}" -n ip -4 addr
sudo nsenter -t "${ROOT_PID}" -n ip route
```

## Related concepts

- [Space](space.md) — owns the network
- [Cell](cell.md) — gets one IP on the bridge
