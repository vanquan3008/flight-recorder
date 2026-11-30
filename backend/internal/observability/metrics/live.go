package metrics

func (registry *Registry) ObserveLiveDropped(count int) {
	registry.liveDropped.Add(float64(count))
}
