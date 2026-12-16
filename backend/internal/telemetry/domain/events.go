package domain

// Event is raised once per message, after it is stored for the first time.
// A duplicate msg_id raises nothing. Alerting (#14) consumes these.
type Event interface {
	// Message returns the stored message the event is about.
	Message() Message
}

// HeartbeatRecorded follows a newly stored heartbeat.
type HeartbeatRecorded struct{ Heartbeat *Heartbeat }

// NetworkCheckRecorded follows a newly stored network check.
type NetworkCheckRecorded struct{ Check *NetworkCheck }

// PowerReadingRecorded follows a newly stored power reading.
type PowerReadingRecorded struct{ Reading *PowerReading }

// PowerOutageRecorded follows a newly stored power outage report.
type PowerOutageRecorded struct{ Outage *PowerOutage }

func (e HeartbeatRecorded) Message() Message    { return e.Heartbeat }
func (e NetworkCheckRecorded) Message() Message { return e.Check }
func (e PowerReadingRecorded) Message() Message { return e.Reading }
func (e PowerOutageRecorded) Message() Message  { return e.Outage }

// Recorded returns the event for a newly stored message.
func Recorded(m Message) Event {
	switch m := m.(type) {
	case *Heartbeat:
		return HeartbeatRecorded{Heartbeat: m}
	case *NetworkCheck:
		return NetworkCheckRecorded{Check: m}
	case *PowerReading:
		return PowerReadingRecorded{Reading: m}
	case *PowerOutage:
		return PowerOutageRecorded{Outage: m}
	}
	return nil
}
