package interop_test

import "time"

// outboxWait supera la espera del primer reintento del outbox.
const outboxWait = 2 * time.Minute
