package chat

import "time"

type Lease struct {
	Owner, RequestID, ExecutionID, WorkerID, Token string
}

const (
	LeaseDuration      = 30 * time.Second
	RenewInterval      = 10 * time.Second
	StopCheckInterval  = 2 * time.Second
	MaintenanceTimeout = 3 * time.Second
)
