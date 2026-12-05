package ui

import (
	"os"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

// doneMsg carries the outcome of the work a spinner is waiting on.
type doneMsg struct{ err error }

// spinnerModel renders a spinner beside a title until the work completes.
type spinnerModel struct {
	spinner spinner.Model
	title   string
	work    func() error
	err     error
}

func (m spinnerModel) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, func() tea.Msg { return doneMsg{err: m.work()} })
}

func (m spinnerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if done, ok := msg.(doneMsg); ok {
		m.err = done.err
		return m, tea.Quit
	}
	updated, cmd := m.spinner.Update(msg)
	m.spinner = updated
	return m, cmd
}

func (m spinnerModel) View() tea.View {
	return tea.NewView(m.spinner.View() + " " + m.title)
}

// RunWithSpinner runs work while displaying a spinner, and returns work's error.
//
// Off a TTY, or when NO_COLOR is set, it simply runs work, so scripted and CI
// invocations produce no animation frames in their logs.
func RunWithSpinner(title string, work func() error) error {
	if Plain(os.Stdout) {
		return work()
	}
	model := spinnerModel{spinner: spinner.New(), title: title, work: work}
	final, err := tea.NewProgram(model).Run()
	if err != nil {
		return err
	}
	if done, ok := final.(spinnerModel); ok {
		return done.err
	}
	return nil
}
