package container

// HealthCheck is the HTTP check of the application a container serves. The times are seconds.
type HealthCheck struct {
	Port       int32
	Path       string
	Interval   float64
	MaxRetries int32
	// InitialDelay is how long a new replica may take to pass its first check. It does not
	// delay that check.
	InitialDelay       float64
	MaxWaitTime        float64
	ExpectedStatusCode int32
}
