package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
)

type destinationKey struct {
	Process  string `json:"process"`
	Outbound string `json:"outbound"`
	Target   string `json:"target"`
}

type destinationRule struct {
	Rule     string   `json:"rule"`
	Payload  string   `json:"payload"`
	Chains   []string `json:"chains"`
	Upload   int64    `json:"upload"`
	Download int64    `json:"download"`
}

type proxyDestination struct {
	destinationKey
	Upload   int64             `json:"upload"`
	Download int64             `json:"download"`
	Details  []destinationRule `json:"details"`
}

func (s *service) handleProxyDestinations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w)
		return
	}
	start, end, err := parseTimeRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rows, err := s.queryProxyDestinations(start, end)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *service) queryProxyDestinations(start, end int64) ([]proxyDestination, error) {
	type ruleKey struct {
		destinationKey
		rule, payload, chains string
	}
	details := make(map[ruleKey]destinationRule)
	add := func(entry aggregatedEntry) {
		target := strings.TrimSpace(entry.Host)
		if target == "" {
			target = entry.DestinationIP
		}
		key := ruleKey{destinationKey{entry.Process, entry.Outbound, target}, entry.Rule, entry.RulePayload, entry.Chains}
		detail := details[key]
		detail.Upload += entry.Upload
		detail.Download += entry.Download
		details[key] = detail
	}

	// Keep a flush from moving the same bytes between the two reads.
	err := func() error {
		s.aggregateFlushMu.Lock()
		defer s.aggregateFlushMu.Unlock()
		rows, err := s.db.Query(`
			SELECT process, outbound, COALESCE(NULLIF(TRIM(host), ''), destination_ip) AS target,
			       rule, rule_payload, chains, SUM(upload), SUM(download)
			FROM traffic_aggregated
			WHERE route_type = 'PROXY' AND bucket_end > ? AND bucket_start <= ?
			GROUP BY process, outbound, target, rule, rule_payload, chains
		`, start, end)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry aggregatedEntry
			if err := rows.Scan(&entry.Process, &entry.Outbound, &entry.Host, &entry.Rule,
				&entry.RulePayload, &entry.Chains, &entry.Upload, &entry.Download); err != nil {
				return err
			}
			add(entry)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, entry := range s.snapshotAggregateEntries(func(entry *aggregatedEntry) bool {
			return entry.RouteType == "PROXY" && aggregateEntryOverlapsRange(*entry, start, end)
		}) {
			add(entry)
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}

	grouped := make(map[destinationKey]*proxyDestination)
	for key, detail := range details {
		row := grouped[key.destinationKey]
		if row == nil {
			row = &proxyDestination{destinationKey: key.destinationKey}
			grouped[key.destinationKey] = row
		}
		detail.Rule = key.rule
		detail.Payload = key.payload
		_ = json.Unmarshal([]byte(key.chains), &detail.Chains)
		row.Upload += detail.Upload
		row.Download += detail.Download
		row.Details = append(row.Details, detail)
	}
	result := make([]proxyDestination, 0, len(grouped))
	for _, row := range grouped {
		sort.Slice(row.Details, func(i, j int) bool {
			a, b := row.Details[i], row.Details[j]
			if a.Upload+a.Download != b.Upload+b.Download {
				return a.Upload+a.Download > b.Upload+b.Download
			}
			if a.Rule != b.Rule {
				return a.Rule < b.Rule
			}
			if a.Payload != b.Payload {
				return a.Payload < b.Payload
			}
			return strings.Join(a.Chains, "\x00") < strings.Join(b.Chains, "\x00")
		})
		result = append(result, *row)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Upload+a.Download != b.Upload+b.Download {
			return a.Upload+a.Download > b.Upload+b.Download
		}
		if a.Process != b.Process {
			return a.Process < b.Process
		}
		if a.Outbound != b.Outbound {
			return a.Outbound < b.Outbound
		}
		return a.Target < b.Target
	})
	return result, nil
}
