package rtl8720dn

import (
	"bytes"
	"testing"
)

func TestRPC_GeneratedStructCodec(t *testing.T) {
	r, d := newBLETestDevice(t)

	// out struct precedes the bool result.
	reply := append(u32b(2), u32b(1)...)
	reply = append(reply, 1, 2, 3, 4, 5, 6, 9, 1)
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, reply)) }
	var ci RPC_T_GAP_CONN_INFO
	if !r.rpc_le_get_conn_info(3, &ci) {
		t.Fatal("result false")
	}
	if ci.ConnState != 2 || ci.Role != 1 || ci.RemoteBd != [6]uint8{1, 2, 3, 4, 5, 6} || ci.RemoteBdType != 9 {
		t.Fatalf("%+v", ci)
	}

	// nullable struct result: flag byte then fields.
	entry := []byte{0, 1, 7, 0x34, 0x12, 5, 6, 0xa, 0xb}
	entry = append(entry, 1, 2, 3, 4, 5, 6, 7, 8)
	entry = append(entry, 9, 10, 11, 12, 13, 14, 15, 16)
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, entry)) }
	e := r.rpc_le_find_key_entry_by_idx(7)
	if e == nil || !e.IsUsed || e.Idx != 7 || e.Flags != 0x1234 || e.LocalBdType != 5 || e.AppData != 6 ||
		e.Reserved != [2]uint8{0xa, 0xb} || e.RemoteBd.Addr != [6]uint8{1, 2, 3, 4, 5, 6} ||
		e.RemoteBd.RemoteBdType != 7 || e.RemoteBd.BondFlags != 8 || e.ResolvedRemoteBd.BondFlags != 16 {
		t.Fatalf("%+v", e)
	}
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, []byte{1})) }
	if e := r.rpc_le_find_key_entry_by_idx(7); e != nil {
		t.Fatalf("want nil, got %+v", e)
	}

	// in struct
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, u32b(0))) }
	r.rpc_le_get_cccd_data(*fullKeyEntry(), &RPC_T_LE_CCCD{})
	want := []byte{1, 2, 0x34, 0x12, 3, 4, 0, 0}
	want = append(want, 1, 2, 3, 4, 5, 6, 7, 8, 1, 2, 3, 4, 5, 6, 7, 8)
	if m := d.sent[len(d.sent)-1]; !bytes.Equal(m.args, want) {
		t.Fatalf("% x", m.args)
	}
}

func fullKeyEntry() *RPC_T_LE_KEY_ENTRY {
	return &RPC_T_LE_KEY_ENTRY{IsUsed: true, Idx: 2, Flags: 0x1234, LocalBdType: 3, AppData: 4,
		RemoteBd:         RPC_T_LE_REMOTE_BD{Addr: [6]uint8{1, 2, 3, 4, 5, 6}, RemoteBdType: 7, BondFlags: 8},
		ResolvedRemoteBd: RPC_T_LE_REMOTE_BD{Addr: [6]uint8{1, 2, 3, 4, 5, 6}, RemoteBdType: 7, BondFlags: 8}}
}
