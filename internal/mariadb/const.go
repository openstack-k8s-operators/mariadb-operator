package mariadb

const (
	// ServiceName -
	ServiceName = "mariadb"

	// ActivePodSelectorKey - Selector key used to configure A/P service behavior
	ActivePodSelectorKey = "statefulset.kubernetes.io/pod-name"

	// FieldManager is the Server-Side Apply field manager name that owns
	// the fields applied by this operator.
	FieldManager = "mariadb-operator"

	// StartupProbeTimeout is the time allowed during the startup probe (in seconds)
	StartupProbeTimeout = 240
)
