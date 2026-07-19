package tui

import (
	"fmt"
	"time"
	"sync"

	ui "github.com/metaspartan/gotui"
	"github.com/metaspartan/gotui/widgets"
	"github.com/karim/tcpje/internal/types"
)

var eventTypeName = map[uint8]string{
	1: "SCHED_WAKEUP", 2: "SCHED_ONCPU",
	3: "SYSCALL_ENTER", 4: "SYSCALL_EXIT",
	5: "TCP_V4_RCV", 6: "DATA_QUEUED",
	7: "SOCK_READABLE", 8: "IRQ_ENTRY",
	9: "SOFTIRQ_ENTRY", 10: "NAPI_GRO",
	11: "ACCEPTQ",
}

type App struct {
	events     chan types.JourneyEvent
	grid       *ui.Grid
	
	header     *widgets.Paragraph
	eventList  *widgets.List
	latBar     *widgets.BarChart
	latPie     *widgets.PieChart
	sparkGroup *widgets.SparklineGroup
	queuePlot  *widgets.Plot
	
	allEvents    []types.JourneyEvent
	recentEvents []types.JourneyEvent
	showModal    bool
	modal        *widgets.Paragraph
	
	mu         sync.Mutex
	
	// Stats
	totalEvents uint64
	maxLatency  float64
	bytesData   []float64
	accqData    []float64
	rqWaitData  []float64
	pidFilter   uint32
	
	inputMode   bool
	inputStr    string
	inputBox    *widgets.Paragraph
}

func NewApp(events chan types.JourneyEvent) *App {
	return &App{
		events:       events,
		bytesData:    make([]float64, 0),
		accqData:     make([]float64, 0),
		rqWaitData:   make([]float64, 0),
		recentEvents: make([]types.JourneyEvent, 0),
	}
}

func (a *App) Run() error {
	if err := ui.Init(); err != nil {
		return fmt.Errorf("failed to initialize termui: %v", err)
	}
	defer ui.Close()

	a.setupWidgets()
	a.setupGrid()
	ui.Render(a.grid)

	uiEvents := ui.PollEvents()
	ticker := time.NewTicker(time.Millisecond * 200).C

	for {
		select {
		case e := <-uiEvents:
			if e.Type == ui.KeyboardEvent {
				if e.ID == "q" || e.ID == "<C-c>" {
					return nil
				}
				if a.inputMode {
					if e.ID == "<Escape>" {
						a.inputMode = false
						ui.Clear()
						ui.Render(a.grid)
						continue
					} else if e.ID == "<Enter>" {
						a.applyInputFilter()
						a.inputMode = false
						ui.Clear()
						ui.Render(a.grid)
						continue
					} else if e.ID == "<Backspace>" || e.ID == "<C-8>" {
						if len(a.inputStr) > 0 {
							a.inputStr = a.inputStr[:len(a.inputStr)-1]
						}
					} else if len(e.ID) == 1 && e.ID[0] >= '0' && e.ID[0] <= '9' {
						a.inputStr += e.ID
					}
					a.showInputBox()
					ui.Render(a.inputBox)
					continue
				}

				if e.ID == "<Escape>" {
					a.showModal = false
					ui.Clear()
					ui.Render(a.grid)
				}
				if e.ID == "f" || e.ID == "/" {
					a.inputMode = true
					a.inputStr = ""
					a.showInputBox()
					ui.Render(a.inputBox)
					continue
				}
				if e.ID == "c" {
					a.inputStr = ""
					a.applyInputFilter()
					ui.Render(a.grid)
					continue
				}
				if e.ID == "<Resize>" {
					payload := e.Payload.(ui.Resize)
					a.grid.SetRect(0, 0, payload.Width, payload.Height)
					ui.Clear()
					if a.showModal {
						a.showHierarchyModal() // resize modal too
						ui.Render(a.modal)
					} else {
						ui.Render(a.grid)
					}
				}
				if a.showModal {
					continue
				}
				if e.ID == "<Up>" {
					a.eventList.ScrollUp()
					ui.Render(a.grid)
				}
				if e.ID == "<Down>" {
					a.eventList.ScrollDown()
					ui.Render(a.grid)
				}
				if e.ID == "<Enter>" {
					if len(a.recentEvents) > 0 {
						a.showHierarchyModal()
						a.showModal = true
						ui.Clear()
						ui.Render(a.modal)
					}
				}
			}
		case evt := <-a.events:
			a.updateState(&evt)
			if !a.showModal && !a.inputMode {
				ui.Render(a.grid)
			}
		case <-ticker:
			if a.showModal {
				ui.Render(a.modal)
			} else if a.inputMode {
				ui.Render(a.inputBox)
			} else {
				ui.Render(a.grid)
			}
		}
	}
}

func (a *App) setupWidgets() {
	// Header
	a.header = widgets.NewParagraph()
	a.header.Text = " 🚀 TCP Journey Explorer - TUI Dashboard [Press 'q' to quit] "
	a.header.BorderStyle.Fg = ui.ColorCyan
	a.header.TextStyle.Fg = ui.ColorWhite
	a.header.TextStyle.Modifier = ui.ModifierBold

	// Event List
	a.eventList = widgets.NewList()
	a.eventList.Title = " Recent Journey Steps "
	a.eventList.TitleStyle.Fg = ui.ColorYellow
	a.eventList.TextStyle.Fg = ui.ColorClear
	a.eventList.WrapText = false

	// Latency Bar Chart
	a.latBar = widgets.NewBarChart()
	a.latBar.Title = " Phase Latency (ns) "
	a.latBar.TitleStyle.Fg = ui.ColorGreen
	a.latBar.BarWidth = 10
	a.latBar.BarGap = 2
	a.latBar.Labels = []string{"IRQ", "TCP", "Sched", "Syscall"}
	a.latBar.BarColors = []ui.Color{ui.ColorRed, ui.ColorBlue, ui.ColorYellow, ui.ColorMagenta}
	a.latBar.LabelStyles = []ui.Style{ui.NewStyle(ui.ColorClear)}
	a.latBar.NumStyles = []ui.Style{ui.NewStyle(ui.ColorWhite)}

	// Latency Pie Chart
	a.latPie = widgets.NewPieChart()
	a.latPie.Title = " Latency Trend (Pie) "
	a.latPie.TitleStyle.Fg = ui.ColorMagenta
	a.latPie.LabelFormatter = func(i int, v float64) string {
		labels := []string{"IRQ", "TCP", "Sched", "Syscall"}
		if i < len(labels) {
			return fmt.Sprintf("%s: %.1f", labels[i], v)
		}
		return fmt.Sprintf("%.1f", v)
	}

	// Sparklines for bytes
	spl := widgets.NewSparkline()
	spl.Title = "Bytes Transferred"
	spl.TitleStyle.Fg = ui.ColorBlue
	spl.LineColor = ui.ColorCyan
	a.sparkGroup = widgets.NewSparklineGroup(spl)
	a.sparkGroup.Title = " Traffic Sparkline "
	a.sparkGroup.TitleStyle.Fg = ui.ColorBlue

	// Queue Scatter Plot
	a.queuePlot = widgets.NewPlot()
	a.queuePlot.Title = " Queue Depths (Scatter) [Yellow=WaitQ(µs), Red=AcceptQ] "
	a.queuePlot.TitleStyle.Fg = ui.ColorRed
	a.queuePlot.Marker = widgets.MarkerDot
	a.queuePlot.AxesColor = ui.ColorWhite
	a.queuePlot.LineColors[0] = ui.ColorYellow
	a.queuePlot.LineColors[1] = ui.ColorRed
	a.queuePlot.Data = [][]float64{{0, 0}, {0, 0}} // Init with 2 lines, 2 points

	// Hierarchy Modal
	a.modal = widgets.NewParagraph()
	a.modal.Title = " Connection Journey Hierarchy [Esc to close] "
	a.modal.TitleStyle.Fg = ui.ColorYellow
	a.modal.BorderStyle.Fg = ui.ColorCyan
	a.modal.TextStyle.Bg = ui.ColorBlack
	a.modal.WrapText = true

	// PID Input Box
	a.inputBox = widgets.NewParagraph()
	a.inputBox.Title = " Filter by PID [Enter to apply | Esc to cancel] "
	a.inputBox.TitleStyle.Fg = ui.ColorGreen
	a.inputBox.BorderStyle.Fg = ui.ColorCyan
	a.inputBox.TextStyle.Fg = ui.ColorWhite
	a.inputBox.TextStyle.Bg = ui.ColorBlack
}

func (a *App) setupGrid() {
	a.grid = ui.NewGrid()
	termWidth, termHeight := ui.TerminalDimensions()
	a.grid.SetRect(0, 0, termWidth, termHeight)

	a.grid.Set(
		ui.NewRow(0.1, a.header),
		ui.NewRow(0.5,
			ui.NewCol(0.4, a.eventList),
			ui.NewCol(0.6,
				ui.NewRow(0.5, a.latBar),
				ui.NewRow(0.5, a.latPie),
			),
		),
		ui.NewRow(0.4,
			ui.NewCol(0.5, a.sparkGroup),
			ui.NewCol(0.5, a.queuePlot),
		),
	)
}

func (a *App) updateState(evt *types.JourneyEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.totalEvents++
	
	// Keep up to 5000 events in memory for retroactive flow tracking
	a.allEvents = append([]types.JourneyEvent{*evt}, a.allEvents...)
	if len(a.allEvents) > 5000 {
		a.allEvents = a.allEvents[:5000]
	}

	// Update charts only if event matches PID (e.g. SYSCALL_EXIT or ACCEPTQ)
	// or if no filter is applied.
	if a.pidFilter == 0 || evt.PID == a.pidFilter {
		a.updateCharts(evt)
	}

	a.refreshList()
}

func (a *App) updateCharts(evt *types.JourneyEvent) {
	// name and migratedStr logic moved to refreshList
	// recentEvents and eventList updates moved to refreshList

	// Calculate latencies if we have timestamps
	var irqLat, tcpLat, schedLat, sysLat float64
	if evt.TIrq > 0 && evt.TSoftirqEntry > evt.TIrq {
		irqLat = float64(evt.TSoftirqEntry - evt.TIrq)
	}
	if evt.TTcpInput > 0 && evt.TDataQueued > evt.TTcpInput {
		tcpLat = float64(evt.TDataQueued - evt.TTcpInput)
	}
	if evt.TSchedWakeup > 0 && evt.TSchedOncpu > evt.TSchedWakeup {
		schedLat = float64(evt.TSchedOncpu - evt.TSchedWakeup)
	}
	if evt.TSyscallEnter > 0 && evt.TSyscallReturn > evt.TSyscallEnter {
		sysLat = float64(evt.TSyscallReturn - evt.TSyscallEnter)
	}

	totalLat := irqLat + tcpLat + schedLat + sysLat
	if totalLat > 0 {
		a.latBar.Data = []float64{irqLat, tcpLat, schedLat, sysLat}
		a.latPie.Data = []float64{irqLat, tcpLat, schedLat, sysLat}
		
		latUs := totalLat / 1000.0
		if latUs > a.maxLatency {
			a.maxLatency = latUs
		}
	}

	// Update sparklines
	if evt.Bytes > 0 {
		a.bytesData = append(a.bytesData, float64(evt.Bytes))
		if len(a.bytesData) > 100 {
			a.bytesData = a.bytesData[1:]
		}
		sparkData := a.bytesData
		if len(sparkData) == 1 {
			sparkData = []float64{sparkData[0], sparkData[0]}
		}
		a.sparkGroup.Sparklines[0].Data = sparkData
	}

	// Update Queue Scatter Plot
	if evt.AcceptqDepth > 0 || evt.RqWaitNs > 0 {
		a.accqData = append(a.accqData, float64(evt.AcceptqDepth))
		a.rqWaitData = append(a.rqWaitData, float64(evt.RqWaitNs)/1000.0) // µs
		
		if len(a.accqData) > 50 {
			a.accqData = a.accqData[1:]
			a.rqWaitData = a.rqWaitData[1:]
		}
		
		d1 := a.rqWaitData
		d2 := a.accqData
		if len(d1) == 1 {
			d1 = []float64{d1[0], d1[0]}
			d2 = []float64{d2[0], d2[0]}
		}
		a.queuePlot.Data = [][]float64{d1, d2}
	}

	// Update Header
	filterStr := "ALL"
	if a.pidFilter != 0 {
		filterStr = fmt.Sprintf("%d", a.pidFilter)
	}
	a.header.Text = fmt.Sprintf(" 🚀 TCP Journey Explorer - TUI Dashboard [Press 'q' to quit | 'f' to search PID | 'c' to clear] | Filter: %s | Total Events: %d | Max Latency: %.2f µs ", filterStr, a.totalEvents, a.maxLatency)
}

func (a *App) refreshList() {
	var filteredRows []string
	var displayEvents []types.JourneyEvent
	
	validFlows := make(map[uint64]bool)
	if a.pidFilter != 0 {
		// First pass: find all flow keys for this PID
		for _, e := range a.allEvents {
			if e.PID == a.pidFilter && e.FlowKey != 0 {
				validFlows[e.FlowKey] = true
			}
		}
	}

	// Second pass: gather all matching events
	for _, e := range a.allEvents {
		if a.pidFilter == 0 || e.PID == a.pidFilter || (e.FlowKey != 0 && validFlows[e.FlowKey]) {
			displayEvents = append(displayEvents, e)
			name := eventTypeName[e.EventType]
			if name == "" {
				name = fmt.Sprintf("EVT_%d", e.EventType)
			}
			migratedStr := ""
			if e.Migrated != 0 {
				migratedStr = " [MIGRATED]"
			}
			item := fmt.Sprintf("[%s] Flow: %x | PID: %d%s | RqWait: %dns", name, e.FlowKey, e.PID, migratedStr, e.RqWaitNs)
			filteredRows = append(filteredRows, item)
			
			if len(filteredRows) >= 50 {
				break
			}
		}
	}
	
	a.recentEvents = displayEvents
	a.eventList.Rows = filteredRows
}

func (a *App) showInputBox() {
	termWidth, termHeight := ui.TerminalDimensions()
	a.inputBox.SetRect(termWidth/2 - 25, termHeight/2 - 2, termWidth/2 + 25, termHeight/2 + 2)
	a.inputBox.Text = fmt.Sprintf("\n  PID: %s_", a.inputStr)
}

func (a *App) applyInputFilter() {
	a.mu.Lock()
	defer a.mu.Unlock()
	
	if a.inputStr == "" {
		a.pidFilter = 0
		return
	}
	
	var pid uint64
	fmt.Sscanf(a.inputStr, "%d", &pid)
	a.pidFilter = uint32(pid)
	
	a.refreshList()
	a.eventList.SelectedRow = 0
}

func (a *App) showHierarchyModal() {
	a.mu.Lock()
	defer a.mu.Unlock()
	idx := a.eventList.SelectedRow
	if idx < 0 || idx >= len(a.recentEvents) {
		return
	}
	evt := a.recentEvents[idx]

	termWidth, termHeight := ui.TerminalDimensions()
	a.modal.SetRect(termWidth/6, termHeight/6, termWidth*5/6, termHeight*5/6)

	text := fmt.Sprintf("Journey for Flow: 0x%x | PID: %d\n", evt.FlowKey, evt.PID)
	text += "--------------------------------------------------------------------------------\n\n"

	// Formatting timestamps
	if evt.TIrq > 0 {
		text += fmt.Sprintf(" ├── Hardware IRQ    (t_irq: %d)\n", evt.TIrq)
		if evt.TSoftirqEntry > evt.TIrq {
			text += fmt.Sprintf(" │    └── +%dns -> SoftIRQ Entry\n", evt.TSoftirqEntry - evt.TIrq)
		}
	} else {
		text += " ├── Hardware IRQ    [Not observed - virtio/localhost path?]\n"
	}
	
	text += " │\n"
	text += " ├── TCP Stack\n"
	if evt.TTcpInput > 0 {
		text += fmt.Sprintf(" │    ├── tcp_v4_rcv (t_tcp_input: %d)\n", evt.TTcpInput)
		if evt.TDataQueued > evt.TTcpInput {
			text += fmt.Sprintf(" │    └── +%dns -> data_queued\n", evt.TDataQueued - evt.TTcpInput)
		}
	} else {
		text += " │    └── [No TCP events captured]\n"
	}

	text += " │\n"
	text += " ├── Scheduler\n"
	if evt.TSchedWakeup > 0 {
		text += fmt.Sprintf(" │    ├── sched_wakeup (t_sched_wakeup: %d, CPU %d)\n", evt.TSchedWakeup, evt.WakeCPU)
		if evt.TSchedOncpu > evt.TSchedWakeup {
			migrated := ""
			if evt.Migrated != 0 {
				migrated = " [MIGRATED]"
			}
			text += fmt.Sprintf(" │    └── +%dns -> sched_oncpu (CPU %d)%s\n", evt.TSchedOncpu - evt.TSchedWakeup, evt.OncpuCPU, migrated)
		}
	} else {
		text += " │    └── [No Scheduler events captured]\n"
	}

	text += " │\n"
	text += " └── Syscall\n"
	if evt.TSyscallEnter > 0 {
		text += fmt.Sprintf("      ├── sys_enter_recvfrom (t_syscall_enter: %d)\n", evt.TSyscallEnter)
		if evt.TSyscallReturn > evt.TSyscallEnter {
			text += fmt.Sprintf("      └── +%dns -> sys_exit_recvfrom\n", evt.TSyscallReturn - evt.TSyscallEnter)
		}
		if evt.PageFaults > 0 {
			text += fmt.Sprintf("\n      * Page Faults during copy: %d\n", evt.PageFaults)
		}
		if evt.Bytes > 0 {
			text += fmt.Sprintf("      * Bytes Read: %d\n", evt.Bytes)
		}
	} else {
		text += "      └── [No Syscall events captured]\n"
	}

	a.modal.Text = text
}
