package gui

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
)

// lockMeshChange serializes read/modify/start operations per instance without holding
// coreMu across the native calls. Waiting route attempts honor their setup deadline.
func (a *App) lockMeshChange(ctx context.Context, id string) (func(), error) {
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a.rt.coreMu.Lock()
		if a.rt.meshChanges == nil {
			a.rt.meshChanges = make(map[string]chan struct{})
		}
		busy := a.rt.meshChanges[id]
		if busy == nil {
			busy = make(chan struct{})
			a.rt.meshChanges[id] = busy
			a.rt.coreMu.Unlock()
			return func() {
				a.rt.coreMu.Lock()
				delete(a.rt.meshChanges, id)
				close(busy)
				a.rt.coreMu.Unlock()
			}, nil
		}
		a.rt.coreMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-busy:
		}
	}
}

// startMeshForwards validates the local bindings after the native start. Only the
// subsequent TLS and application exchange can confirm the remote service.
func startMeshForwards(mgr *mesh.Manager, cfg mesh.Config) error {
	if err := mgr.Start(cfg); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, pf := range cfg.PortForwards {
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(pf.LocalPort))
		for {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
			if err == nil {
				_ = conn.Close()
				break
			}
			select {
			case <-ctx.Done():
				return errors.New("mesh listener unavailable")
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
	return nil
}

// ensureMeshForward reuses a confirmed listener or adds just the selected target.
// Clone before appending because readers may still hold a previous configuration snapshot.
func ensureMeshForward(cfg *mesh.Config, ip string, port int, patch func(string, string, int) (int, error)) (int, error) {
	for _, pf := range cfg.PortForwards {
		if pf.RemoteHost == ip && pf.RemotePort == port {
			return pf.LocalPort, nil
		}
	}
	local, err := patch(cfg.Instance, ip, port)
	if err != nil {
		return 0, err
	}
	if slices.ContainsFunc(cfg.PortForwards, func(p mesh.PortForward) bool { return p.LocalPort == local }) {
		return 0, errors.New("mesh listener conflict")
	}
	cfg.PortForwards = append(slices.Clone(cfg.PortForwards), mesh.PortForward{LocalPort: local, RemoteHost: ip, RemotePort: port})
	return local, nil
}

// meshForward adds one target to the current instance and publishes its confirmed port.
func (a *App) meshForward(ctx context.Context, id, ip string, port int) (int, error) {
	a.mu.Lock()
	epoch := a.meshEpoch[id]
	a.mu.Unlock()
	release, err := a.lockMeshChange(ctx, id)
	if err != nil {
		return 0, err
	}
	defer release()
	if port < 1 || port > 65535 || !a.currentMeshIntent(id, epoch, true) {
		return 0, errors.New(L.CompanionNoRoute())
	}
	a.rt.coreMu.Lock()
	mgr := a.rt.meshMgr
	cfg, ok := a.rt.meshCfgs[id]
	delegated := a.rt.lastDelegated[id].Decision == arbitrator.DelegatedToHub
	a.rt.coreMu.Unlock()
	if mgr == nil || !ok || !cfg.Enabled || cfg.Instance != id || delegated || ctx.Err() != nil {
		return 0, errors.New(L.CompanionNoRoute())
	}
	local, err := ensureMeshForward(&cfg, ip, port, mgr.AddForward)
	if err != nil {
		return 0, err
	}
	if !a.currentMeshIntent(id, epoch, true) {
		return 0, errors.New(L.CompanionNoRoute())
	}
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	if _, current := a.rt.meshCfgs[id]; !current || a.rt.meshMgr != mgr || a.rt.lastDelegated[id].Decision == arbitrator.DelegatedToHub {
		return 0, errors.New(L.CompanionNoRoute())
	}
	// A synchronous native commit survives cancellation of the initiating dial.
	a.rt.meshCfgs[id] = cfg
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return local, nil
}
