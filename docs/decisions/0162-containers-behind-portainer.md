# 0162 — Deleted containers behind Portainer, and "I removed it"

Status: accepted
Date: 2026-12-27
Amends: 0151 (deleted containers), 0097 (how to fix)

## Context
0151 left Portainer out: it lists several Docker hosts, and one that doesn't answer looks the same as its containers being deleted. So a container that was deleted on purpose
stayed as "gone", with an alert that could not be closed (issue 27). The steps beside it spoke of power and network cables. And a host that Portainer couldn't reach did make its
containers "gone", although the guide said that they keep their last state.

## Decision
- **Each Docker host behind Portainer decides about its own containers** (`Snapshot.GuestLists`). Its list counts when it is whole: as many containers as Docker itself says there are
  (`/info`, `Containers`). Portainer leaves out containers its token may not see and ones hidden in its settings; such a list deletes nothing.
- **A host that doesn't answer keeps its state** (`Snapshot.Unread`), and its containers too, as when a whole source fails.
- **"I removed it"** for any device that is gone: on its page, and on the alert for everything in it that is still gone. It asks first and names what goes.
  `DELETE /api/devices/{id}` takes a device that is gone, not only one added by hand. One that a source still sees is refused, since it would come back.
- **A scan that began before that** doesn't write the device back (`removedMeanwhile`), unless it found it.
- **Steps of their own for a VM, container or app that is gone**: does it still exist, can its host be asked, and what to press.

## Consequences
- With a token that can't see all containers, a deleted one is still "gone", and the button is the way out.
- In a Docker Swarm read through Portainer's agent the list spans several machines and never matches the count: the button there too.
- A Kubernetes cluster decides the same way since 2026-12-28 (tried on K3s): when its Deployments, StatefulSets, DaemonSets and pods could all be read, an app that is missing was deleted.
- An environment that was taken out of Portainer isn't "unread": its containers are gone.
