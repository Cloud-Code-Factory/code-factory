package workers

// ProbeScript is the script s's readiness check runs on the worker for accounts.
func ProbeScript(s SSH, accounts []Account) string { return s.probe(accounts, nil, nil) }
