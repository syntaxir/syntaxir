package flowpass

// FormNames returns the names of the passes of forms in the order they run.
func FormNames() []string { return names(FormPasses) }
