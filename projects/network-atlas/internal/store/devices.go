package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

// deviceNoun names a device in errors.
const deviceNoun = "device"

// Devices returns every device, the first seen first.
func (s *Store) Devices(ctx context.Context) ([]model.Device, error) {
	var devices []model.Device
	err := s.view(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		devices, err = loadDevices(ctx, tx, "")
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the devices: %w", err)
	}
	return devices, nil
}

// Device returns one device.
func (s *Store) Device(ctx context.Context, id string) (model.Device, error) {
	var device model.Device
	err := s.view(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		device, err = loadDevice(ctx, tx, id)
		return err
	})
	if err != nil {
		return model.Device{}, fmt.Errorf("read a device: %w", err)
	}
	return device, nil
}

// DeleteDevice forgets a device with everything kept about it but its changes.
func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return deleteDevice(ctx, tx, id)
	})
	if err != nil {
		return fmt.Errorf("forget a device: %w", err)
	}
	s.scrubPending.Store(true)
	s.scrub(ctx)
	return nil
}

// deleteDevice relies on the foreign keys to remove the dependent rows.
func deleteDevice(ctx context.Context, tx *sql.Tx, id string) error {
	result, err := tx.ExecContext(ctx, "DELETE FROM devices WHERE id = ?", id)
	if err != nil {
		return err
	}
	return requireRow(result, deviceNoun, id)
}

func loadDevice(ctx context.Context, q querier, id string) (model.Device, error) {
	if id == "" {
		return model.Device{}, notFound(deviceNoun, id)
	}
	devices, err := loadDevices(ctx, q, id)
	if err != nil {
		return model.Device{}, err
	}
	if len(devices) == 0 {
		return model.Device{}, notFound(deviceNoun, id)
	}
	return devices[0], nil
}

// loadDevices reads one device, or all of them when id is empty.
func loadDevices(ctx context.Context, q querier, id string) ([]model.Device, error) {
	var one, dependent conditions
	one.add(id != "", "id = ?", id)
	dependent.add(id != "", ofDevice, id)
	devices, err := collect(ctx, q, scanDevice, `SELECT id, mac, private_mac, this_machine, gateway,
		known, state, reach, first_seen, last_seen, last_seen_by_json, peripherals_json, missed_sweeps,
		evidence_hash FROM devices`+one.where()+" ORDER BY first_seen, id", one.args...)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*model.Device, len(devices))
	for index := range devices {
		byID[devices[index].ID] = &devices[index]
	}
	if err := loadDependents(ctx, q, byID, dependent); err != nil {
		return nil, err
	}
	for index := range devices {
		slices.SortStableFunc(devices[index].Facts, func(a, b model.Fact) int {
			if order := strings.Compare(string(a.Field), string(b.Field)); order != 0 {
				return order
			}
			return compareFacts(a, b)
		})
		resolve(&devices[index])
	}
	return devices, nil
}

func scanDevice(rows *sql.Rows) (model.Device, error) {
	device := model.Device{
		LastSeenBy: []string{}, Addresses: []model.Address{}, Services: []model.Service{}, Facts: []model.Fact{},
	}
	err := rows.Scan(&device.ID, &device.MAC, &device.PrivateMAC, &device.ThisMachine, &device.Gateway,
		&device.Known, &device.State, &device.Reach, timeColumn{&device.FirstSeen}, timeColumn{&device.LastSeen},
		jsonColumn{&device.LastSeenBy}, jsonColumn{&device.Peripherals}, &device.MissedSweeps, &device.EvidenceHash)
	return device, err
}

// loadDependents adds the rows of the other tables to their devices.
func loadDependents(ctx context.Context, q querier, devices map[string]*model.Device, filter conditions) error {
	where := filter.where()
	err := each(ctx, q, func(rows *sql.Rows) error {
		var id string
		var address model.Address
		err := rows.Scan(&id, &address.IP, &address.Family, &address.Interface, &address.Current,
			timeColumn{&address.FirstSeen}, timeColumn{&address.LastSeen})
		if err == nil {
			devices[id].Addresses = append(devices[id].Addresses, address)
		}
		return err
	}, `SELECT device_id, ip, family, interface, current, first_seen, last_seen
		FROM addresses`+where+inPosition, filter.args...)
	if err != nil {
		return err
	}
	err = each(ctx, q, func(rows *sql.Rows) error {
		var id string
		var service model.Service
		err := rows.Scan(&id, &service.Name, &service.Instance, &service.Label, &service.Protocol, &service.Port,
			&service.Source, &service.Exposure, jsonColumn{&service.Binds}, &service.Process,
			timeColumn{&service.FirstSeen}, timeColumn{&service.LastSeen})
		if err == nil {
			devices[id].Services = append(devices[id].Services, service)
		}
		return err
	}, `SELECT device_id, name, instance, label, protocol, port, source, exposure, binds_json, process,
		first_seen, last_seen FROM services`+where+inPosition, filter.args...)
	if err != nil {
		return err
	}
	err = each(ctx, q, func(rows *sql.Rows) error {
		id, fact, err := scanFact(rows)
		if err == nil {
			devices[id].Facts = append(devices[id].Facts, fact)
		}
		return err
	}, "SELECT "+factColumns+" FROM facts"+where+" ORDER BY id", filter.args...)
	if err != nil {
		return err
	}
	states, err := loadEnrichments(ctx, q, filter)
	for _, state := range states {
		devices[state.DeviceID].Enrichment = state.Status
	}
	return err
}

// inPosition gives the rows of each device in the order they were saved.
const inPosition = " ORDER BY device_id, position"

const factColumns = "device_id, id, field, source, level, port, value, observed_at, detail, suggestion_json"

func scanFact(rows *sql.Rows) (string, model.Fact, error) {
	var deviceID string
	var fact model.Fact
	err := rows.Scan(&deviceID, &fact.ID, &fact.Field, &fact.Source, &fact.Level, &fact.Port, &fact.Value,
		timeColumn{&fact.ObservedAt}, &fact.Detail, jsonColumn{&fact.Suggestion})
	return deviceID, fact, err
}

// Host returns the zero Host before SaveHost.
func (s *Store) Host(ctx context.Context) (model.Host, error) {
	var host model.Host
	err := s.reader.QueryRowContext(ctx, "SELECT hostname, kernel, interface FROM host").
		Scan(&host.Hostname, &host.Kernel, &host.Interface)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return model.Host{}, fmt.Errorf("read the host: %w", err)
	}
	return host, nil
}

// SaveHost replaces the description of this machine.
func (s *Store) SaveHost(ctx context.Context, host model.Host) error {
	err := s.update(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO host (id, hostname, kernel, interface) VALUES (1, ?, ?, ?)",
			host.Hostname, host.Kernel, host.Interface)
		return err
	})
	if err != nil {
		return fmt.Errorf("save the host: %w", err)
	}
	return nil
}
