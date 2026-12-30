// Package identity folds observations into devices and works out what changed.
// Its Merger implements model.Merger; the comments in internal/model are the
// contract, and this comment records the choices they leave open.
//
// Matching. A device is keyed by its MAC address. Within one round, an
// observation without a MAC takes the one that another observation gives for the
// same address; otherwise it is matched to the device that holds the address.
// A record without a MAC that later turns out to have one keeps its ID, or is
// merged into the device with that MAC. A private MAC only takes over a record
// that was made less than an hour before and that the user never touched: any
// other merge of a private MAC is left to the user. A new device needs an
// observation that shows it is present, so a cached or lost neighbour entry, or
// a lookup, never makes one, and one without a MAC needs an IPv4 address.
//
// Addresses. An IPv4 address that the device never held replaces the earlier
// ones on the same interface at once. One that returns is added beside them, and
// a sweep that no longer sees an address on its subnets retires it, as does a
// lost neighbour entry or another device taking it. A device always keeps one
// current address of each family it had, so that sweeps can go on counting it.
//
// Changes. A device's services are not reported as added while it is new, nor is
// the first list of this machine's sockets. A socket that is not listed any more
// is removed at once; another service only once a sweep or inventory lists the
// device's services from the same source without it, two days after it was last
// seen. A batch more than an hour older than what is stored, as when an old run
// is imported, changes no present state.
//
// Sightings record only observations that show the device is present. Those of
// the listen tier are rounded down to ten minutes, so that the Store keeps one
// per device, source and address in that time.
package identity
