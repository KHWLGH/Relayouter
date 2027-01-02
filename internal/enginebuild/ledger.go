package main

// Use Magpie's immutable log blocks for both paths. A raw JSON tail would
// miss retry handoffs, field normalization and the last incomplete line.
func gatewayTail(s string) string {
	return s + `
// Filtered consults the most recently loaded clear marks. Establish
// them before reading the diagnostic lane, even in a fresh worker.
func RelayouterClearKey() string { return clearedKey() }

// RelayouterLogPosition identifies the exact bytes consumed by the ledger.
// Reading the file again here could claim writes which arrived after Visit.
func RelayouterLogPosition() (int64, string) {
    logIndex.Lock()
    defer logIndex.Unlock()
    s := logIndex.snapshot
    if s == nil || s.path != Path() || s.broke != nil || s.unknown { return 0, "" }
    return s.off, s.hash
}

// RelayouterGatewayTail returns only independent gateway additions. A new
// session match can remove an old row, a retry can change a failed request
// into a handoff, and a diagnostic can change the order of tied rows.
// In all those cases use the ordinary ledger and probe readers instead.
func RelayouterGatewayTail(off int64, hash string, hasSessions bool, zone *time.Location) ([]Row, bool) {
    s := readLogSnapshot()
    if off <= 0 || hash == "" || s.off <= off || s.hash == "" || s.broke != nil ||
        s.unknown || logRecordHash(s.path, off) != hash { return nil, false }
    var open chunkRows
    defer open.release()
    if n := len(s.probes); n > 0 {
        c := open.of(s.probes[n-1])
        if len(c.Rows) == 0 || c.Rows[len(c.Rows)-1].Order > off { return nil, false }
    }
    // A small append can straddle a block boundary. Entries are in log
    // order, each Order is the end offset, and routes reset at each block.
    var recs []Record
    start := max(0,len(s.blocks)-2)
    for n, block := range s.blocks[start:] {
        c := open.of(block)
        if n == 0 && start > 0 && (len(c.Rows) == 0 || c.Rows[0].Order > off) { return nil, false }
        prior := map[int64]bool{}
        for i, p := range c.Rows {
            if p.Order <= off {
                if p.RouteID != 0 { prior[p.RouteID] = true }
                continue
            }
            if prior[p.RouteID] { return nil, false }
            recs = append(recs, c.row(i).Record)
        }
    }
    if len(recs) == 0 || hasSessions && relayouterMayMatch(recs) { return nil, false }
    readCleared()
    rows, _, _, _ := ledgerWithShared(time.Time{},time.Time{},Filter{Zone: zone}, recs,nil,nil)
    return rows, len(rows)>0
}

// Match candidates can include a previously hidden duplicate, so checking
// just the published requests isn't sufficient. Compare every kind of join
// key against the same session reader as LedgerOfAt, without pricing or
// rebuilding rows. A collision across key types just forces a full join.
func relayouterMayMatch(recs []Record) bool {
    ids:=make(map[string]bool)
    for _,r:=range recs {
        if agyGateway(ReportedAs(r.Agent)) { return true }
        ids[r.RequestID],ids[r.ResponseID]=true,true
        ids[r.NativeSession],ids[r.Session]=true,true
    }
    delete(ids,"")
    if len(ids)==0 { return false }
    reader:=LogCalls
    if reader==nil { reader=sessions.Calls }
    for _,c:=range reader(time.Time{}) {
        if ids[c.Session] || ids[c.Msg] || ids[c.RequestID] || ids[c.ResponseID] { return true }
    }
    return false
}
`
}
