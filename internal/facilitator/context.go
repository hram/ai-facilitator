package facilitator

func (b *bot) contextSteps(k thread, goal string) []contextStep {
	if goal == "" {
		return nil
	}
	var progress []contextStep
	for _, step := range b.db.steps(k.Chat) {
		if step.Goal != goal || step.Topic != k.Topic || step.Confirmation == "" {
			continue
		}
		progress = append(progress, contextStep{ID: step.Id, State: step.State, Text: limit(step.Text, 300), Result: limit(step.Result, 300), Blocker: limit(step.Blocker, 300)})
	}
	return last(progress, 10)
}
