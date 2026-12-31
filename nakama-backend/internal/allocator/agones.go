// Package allocator calls Agones GameServerAllocation using least-privilege
// in-cluster RBAC credentials (ServiceAccount token) so game clients never see K8s APIs.
package allocator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// CounterSelector expresses Agones Counters allocation filtering (multi-room density).
type CounterSelector struct {
	MinCount     int64 `json:"minCount,omitempty"`
	MinAvailable int64 `json:"minAvailable,omitempty"`
}

// CounterAction atomically updates a GameServer Counter upon successful allocation.
type CounterAction struct {
	Action string `json:"action"` // Increment | Decrement
	Amount int64  `json:"amount"`
}

// AllocationRequest matches allocation.agones.dev/v1 GameServerAllocation CRD.
type AllocationRequest struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Spec       struct {
		Selectors []struct {
			MatchLabels map[string]string          `json:"matchLabels"`
			Counters    map[string]CounterSelector `json:"counters,omitempty"`
		} `json:"selectors"`
		Counters map[string]CounterAction `json:"counters,omitempty"`
	} `json:"spec"`
}

// AllocationResult contains the minimal endpoint details returned to the Matchmaker Director.
type AllocationResult struct {
	GameServerName string
	Address        string
	Port           int
	State          string
}

// BuildMultiRoomAllocation constructs a GameServerAllocation request filtering Pods
// that have at least 1 free room slot in the "rooms" Counter and atomically increments it.
func BuildMultiRoomAllocation(fleetName string) AllocationRequest {
	var req AllocationRequest
	req.APIVersion = "allocation.agones.dev/v1"
	req.Kind = "GameServerAllocation"
	sel := struct {
		MatchLabels map[string]string          `json:"matchLabels"`
		Counters    map[string]CounterSelector `json:"counters,omitempty"`
	}{
		MatchLabels: map[string]string{"agones.dev/fleet": fleetName},
		Counters:    map[string]CounterSelector{"rooms": {MinAvailable: 1}},
	}
	req.Spec.Selectors = append(req.Spec.Selectors, sel)
	req.Spec.Counters = map[string]CounterAction{
		"rooms": {Action: "Increment", Amount: 1},
	}
	return req
}

// Client submits GameServerAllocation requests to the Kubernetes API server.
type Client struct {
	APIServer string
	Namespace string
	FleetName string
	Token     string
	HTTP      *http.Client
}

// Allocate requests one Multi-Room slot from Agones and returns the GameServer UDP endpoint.
func (c *Client) Allocate(ctx context.Context) (AllocationResult, error) {
	if c.APIServer == "" || c.Namespace == "" || c.FleetName == "" {
		return AllocationResult{}, errors.New("allocator: missing APIServer, Namespace, or FleetName")
	}
	body, err := json.Marshal(BuildMultiRoomAllocation(c.FleetName))
	if err != nil {
		return AllocationResult{}, err
	}
	url := fmt.Sprintf("%s/apis/allocation.agones.dev/v1/namespaces/%s/gameserverallocations", c.APIServer, c.Namespace)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return AllocationResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return AllocationResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return AllocationResult{}, fmt.Errorf("allocator: unexpected HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Status struct {
			State          string `json:"state"`
			GameServerName string `json:"gameServerName"`
			Address        string `json:"address"`
			Ports          []struct {
				Port int `json:"port"`
			} `json:"ports"`
		} `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return AllocationResult{}, err
	}
	if parsed.Status.State != "Allocated" || len(parsed.Status.Ports) == 0 {
		return AllocationResult{}, fmt.Errorf("allocator: allocation not ready (state=%s)", parsed.Status.State)
	}
	return AllocationResult{
		GameServerName: parsed.Status.GameServerName,
		Address:        parsed.Status.Address,
		Port:           parsed.Status.Ports[0].Port,
		State:          parsed.Status.State,
	}, nil
}
