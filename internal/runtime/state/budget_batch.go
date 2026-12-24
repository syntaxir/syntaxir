package state

// ChargeBatch counts the n units of a run of events that an engine counted in a local counter
// instead of charging each (design record 093, Units): it is Charge of their sum, which leaves the
// counter, the last check and the limit decision where charging each event would, provided that no
// event of the run but its last reached a check, which TripIn bounds. It is safe on a nil receiver.
func (c *BudgetControl) ChargeBatch(n uint64) { c.Charge(n) }

// TripIn returns the number of units that a run of events may count before the event that reaches
// the next check of the counter (chargeSlow): the event whose units reach the poll interval or pass
// the compute limit. A counter that charges the run with ChargeBatch at that event, or sooner,
// checks where charging each event would. It returns at least 1.
func (c *BudgetControl) TripIn() uint64 {
	if c.SinceCheck >= BudgetCheckInterval {
		return 1
	}
	t := BudgetCheckInterval - c.SinceCheck
	if l := c.Limits.Compute; l != 0 {
		if c.Used >= l {
			return 1
		}
		t = min(t, l-c.Used+1)
	}
	return t
}
