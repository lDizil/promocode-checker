package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

func (s *Store) RegisterNode(ctx context.Context, input domain.RegisterNodeInput) (domain.RegisterNodeResult, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.RegisterNodeResult{}, wrapQueryErr("begin register node tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	var node domain.Node
	err = tx.QueryRow(ctx, `
		INSERT INTO nodes (name, node_type, status, version, metadata, last_heartbeat_at, created_at, updated_at)
		VALUES ($1, $2, 'online', $3, $4, $5, $5, $5)
		ON CONFLICT (name) DO UPDATE SET
			node_type = EXCLUDED.node_type,
			status = CASE WHEN nodes.status = 'draining' THEN 'draining' ELSE 'online' END,
			version = EXCLUDED.version,
			metadata = EXCLUDED.metadata,
			last_heartbeat_at = EXCLUDED.last_heartbeat_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, name, node_type, status, version, metadata, last_heartbeat_at, created_at, updated_at
	`, input.Name, input.NodeType, input.Version, normalizeJSONObject(input.Metadata), now).Scan(
		&node.ID, &node.Name, &node.NodeType, &node.Status, &node.Version,
		&node.Metadata, &node.LastHeartbeatAt, &node.CreatedAt, &node.UpdatedAt,
	)
	if err != nil {
		return domain.RegisterNodeResult{}, wrapQueryErr("upsert node", err)
	}

	devices := make([]domain.Device, 0, len(input.Devices))
	for _, dev := range input.Devices {
		var saved domain.Device
		err = tx.QueryRow(ctx, `
			INSERT INTO devices (
				node_id, external_id, platform, is_physical, os_version, installed_apps,
				slot_status, rotation_status, last_heartbeat_at, created_at, updated_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, 'idle', 'active', $7, $7, $7)
			ON CONFLICT (node_id, external_id) DO UPDATE SET
				platform = EXCLUDED.platform,
				is_physical = EXCLUDED.is_physical,
				os_version = EXCLUDED.os_version,
				installed_apps = EXCLUDED.installed_apps,
				slot_status = CASE WHEN devices.slot_status = 'offline' THEN 'idle' ELSE devices.slot_status END,
				last_heartbeat_at = EXCLUDED.last_heartbeat_at,
				updated_at = EXCLUDED.updated_at
			RETURNING id, node_id, external_id, platform, is_physical, os_version, installed_apps,
			          slot_status, rotation_status, battery_pct, temp_c, last_heartbeat_at, created_at, updated_at
		`, node.ID, dev.ExternalID, dev.Platform, dev.IsPhysical, dev.OSVersion, normalizeStringSlice(dev.InstalledApps), now).Scan(
			&saved.ID, &saved.NodeID, &saved.ExternalID, &saved.Platform, &saved.IsPhysical, &saved.OSVersion,
			&saved.InstalledApps, &saved.SlotStatus, &saved.RotationStatus, &saved.BatteryPct, &saved.TempC,
			&saved.LastHeartbeatAt, &saved.CreatedAt, &saved.UpdatedAt,
		)
		if err != nil {
			return domain.RegisterNodeResult{}, wrapQueryErr("upsert device", err)
		}
		saved.InstalledApps = normalizeStringSlice(saved.InstalledApps)
		devices = append(devices, saved)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.RegisterNodeResult{}, wrapQueryErr("commit register node tx", err)
	}
	node.Devices = devices
	return domain.RegisterNodeResult{Node: node, Devices: devices}, nil
}

func (s *Store) RecordHeartbeat(ctx context.Context, nodeID uuid.UUID, updates []domain.HeartbeatDeviceInput) (domain.HeartbeatResult, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.HeartbeatResult{}, wrapQueryErr("begin heartbeat tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	var nodeStatus string
	err = tx.QueryRow(ctx, `
		UPDATE nodes
		SET status = CASE WHEN status = 'offline' THEN 'online' ELSE status END,
		    last_heartbeat_at = $2,
		    updated_at = $2
		WHERE id = $1
		RETURNING status
	`, nodeID, now).Scan(&nodeStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.HeartbeatResult{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.HeartbeatResult{}, wrapQueryErr("update node heartbeat", err)
	}

	for _, upd := range updates {
		if _, execErr := tx.Exec(ctx, `
			UPDATE devices
			SET slot_status = $3,
			    battery_pct = COALESCE($4, battery_pct),
			    temp_c = COALESCE($5, temp_c),
			    last_heartbeat_at = $6,
			    updated_at = $6
			WHERE node_id = $1 AND external_id = $2
		`, nodeID, upd.ExternalID, upd.SlotStatus, upd.BatteryPct, upd.TempC, now); execErr != nil {
			return domain.HeartbeatResult{}, wrapQueryErr("update device heartbeat", execErr)
		}
	}

	rows, err := tx.Query(ctx, `
		SELECT id, node_id, external_id, platform, is_physical, os_version, installed_apps,
		       slot_status, rotation_status, battery_pct, temp_c, last_heartbeat_at, created_at, updated_at
		FROM devices
		WHERE node_id = $1
		ORDER BY external_id ASC
	`, nodeID)
	if err != nil {
		return domain.HeartbeatResult{}, wrapQueryErr("select node devices", err)
	}
	defer rows.Close()

	devices, err := scanDevices(rows)
	if err != nil {
		return domain.HeartbeatResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.HeartbeatResult{}, wrapQueryErr("commit heartbeat tx", err)
	}
	return domain.HeartbeatResult{NodeStatus: nodeStatus, Devices: devices}, nil
}

func (s *Store) ListNodes(ctx context.Context) ([]domain.Node, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, node_type, status, version, metadata, last_heartbeat_at, created_at, updated_at
		FROM nodes
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, wrapQueryErr("list nodes", err)
	}
	defer rows.Close()

	nodes := make([]domain.Node, 0)
	nodeIndex := make(map[uuid.UUID]int)
	for rows.Next() {
		var n domain.Node
		if scanErr := rows.Scan(
			&n.ID, &n.Name, &n.NodeType, &n.Status, &n.Version,
			&n.Metadata, &n.LastHeartbeatAt, &n.CreatedAt, &n.UpdatedAt,
		); scanErr != nil {
			return nil, wrapQueryErr("scan node", scanErr)
		}
		n.Devices = make([]domain.Device, 0)
		nodeIndex[n.ID] = len(nodes)
		nodes = append(nodes, n)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, wrapQueryErr("iterate nodes", rowsErr)
	}

	allDevices, err := s.ListDevices(ctx, domain.DeviceFilter{})
	if err != nil {
		return nil, err
	}
	for i := range allDevices {
		dev := allDevices[i]
		idx, ok := nodeIndex[dev.NodeID]
		if !ok {
			continue
		}
		nodes[idx].Devices = append(nodes[idx].Devices, dev)
		nodes[idx].DeviceCount++
		if dev.RotationStatus == domain.RotationActive {
			nodes[idx].ActiveDevices++
		}
		if dev.SlotStatus == domain.SlotStatusBusy {
			nodes[idx].BusyDevices++
		}
	}
	return nodes, nil
}

func (s *Store) ListDevices(ctx context.Context, filter domain.DeviceFilter) ([]domain.Device, error) {
	var where []string
	var args []any

	if filter.NodeID != nil {
		args = append(args, *filter.NodeID)
		where = append(where, fmt.Sprintf("node_id = $%d", len(args)))
	}
	if filter.Platform != "" {
		args = append(args, filter.Platform)
		where = append(where, fmt.Sprintf("platform = $%d", len(args)))
	}
	if filter.RotationStatus != "" {
		args = append(args, filter.RotationStatus)
		where = append(where, fmt.Sprintf("rotation_status = $%d", len(args)))
	}
	if filter.SlotStatus != "" {
		args = append(args, filter.SlotStatus)
		where = append(where, fmt.Sprintf("slot_status = $%d", len(args)))
	}

	query := `
		SELECT id, node_id, external_id, platform, is_physical, os_version, installed_apps,
		       slot_status, rotation_status, battery_pct, temp_c, last_heartbeat_at, created_at, updated_at
		FROM devices`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY node_id ASC, external_id ASC"

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, wrapQueryErr("list devices", err)
	}
	defer rows.Close()

	return scanDevices(rows)
}

func (s *Store) UpdateNodeStatus(ctx context.Context, id uuid.UUID, status string) (domain.Node, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Node{}, wrapQueryErr("begin update node status tx", err)
	}
	defer rollbackQuietly(ctx, tx)

	var node domain.Node
	err = tx.QueryRow(ctx, `
		UPDATE nodes
		SET status = $2,
		    updated_at = $3
		WHERE id = $1
		RETURNING id, name, node_type, status, version, metadata, last_heartbeat_at, created_at, updated_at
	`, id, status, now).Scan(
		&node.ID, &node.Name, &node.NodeType, &node.Status, &node.Version,
		&node.Metadata, &node.LastHeartbeatAt, &node.CreatedAt, &node.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Node{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Node{}, wrapQueryErr("update node status", err)
	}

	if status == domain.NodeStatusOffline {
		if _, execErr := tx.Exec(ctx, `
			UPDATE devices
			SET slot_status = 'offline',
			    updated_at = $2
			WHERE node_id = $1 AND slot_status <> 'offline'
		`, id, now); execErr != nil {
			return domain.Node{}, wrapQueryErr("mark node devices offline", execErr)
		}
	}

	rows, err := tx.Query(ctx, `
		SELECT id, node_id, external_id, platform, is_physical, os_version, installed_apps,
		       slot_status, rotation_status, battery_pct, temp_c, last_heartbeat_at, created_at, updated_at
		FROM devices
		WHERE node_id = $1
		ORDER BY external_id ASC
	`, id)
	if err != nil {
		return domain.Node{}, wrapQueryErr("select updated node devices", err)
	}
	devices, err := scanDevices(rows)
	rows.Close()
	if err != nil {
		return domain.Node{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Node{}, wrapQueryErr("commit update node status tx", err)
	}

	node.Devices = devices
	node.DeviceCount = len(devices)
	for i := range devices {
		if devices[i].RotationStatus == domain.RotationActive {
			node.ActiveDevices++
		}
		if devices[i].SlotStatus == domain.SlotStatusBusy {
			node.BusyDevices++
		}
	}
	return node, nil
}

func (s *Store) UpdateDeviceRotation(ctx context.Context, id uuid.UUID, rotationStatus string) (domain.Device, error) {
	var dev domain.Device
	err := s.pool.QueryRow(ctx, `
		UPDATE devices
		SET rotation_status = $2,
		    updated_at = $3
		WHERE id = $1
		RETURNING id, node_id, external_id, platform, is_physical, os_version, installed_apps,
		          slot_status, rotation_status, battery_pct, temp_c, last_heartbeat_at, created_at, updated_at
	`, id, rotationStatus, s.now()).Scan(
		&dev.ID, &dev.NodeID, &dev.ExternalID, &dev.Platform, &dev.IsPhysical, &dev.OSVersion,
		&dev.InstalledApps, &dev.SlotStatus, &dev.RotationStatus, &dev.BatteryPct, &dev.TempC,
		&dev.LastHeartbeatAt, &dev.CreatedAt, &dev.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Device{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Device{}, wrapQueryErr("update device rotation", err)
	}
	dev.InstalledApps = normalizeStringSlice(dev.InstalledApps)
	return dev, nil
}

func scanDevices(rows pgx.Rows) ([]domain.Device, error) {
	devices := make([]domain.Device, 0)
	for rows.Next() {
		var dev domain.Device
		if err := rows.Scan(
			&dev.ID, &dev.NodeID, &dev.ExternalID, &dev.Platform, &dev.IsPhysical, &dev.OSVersion,
			&dev.InstalledApps, &dev.SlotStatus, &dev.RotationStatus, &dev.BatteryPct, &dev.TempC,
			&dev.LastHeartbeatAt, &dev.CreatedAt, &dev.UpdatedAt,
		); err != nil {
			return nil, wrapQueryErr("scan device", err)
		}
		dev.InstalledApps = normalizeStringSlice(dev.InstalledApps)
		devices = append(devices, dev)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("iterate devices", err)
	}
	return devices, nil
}
