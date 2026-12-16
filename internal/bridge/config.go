package bridge

import (
	"encoding/json"
	"github.com/itokun99/prabu/internal/paths"
	"strings"
)

type PatchOperation struct {
	Operation string          `json:"op"`
	Path      string          `json:"path"`
	Value     json.RawMessage `json:"value"`
}

// OmoHostUnitContent builds the systemd user unit that keeps the OMO RPC
// host alive. The host daemon is launched via `omo host ensure`, which
// starts or reuses the shared RPC host bound to ~/.omo/agent/rpc/rpc.sock.
//
// SENPI_RPC_HOST_COLD_START=persistent disables OMO's default transient
// lifecycle: a transient host idle-exits after 15 minutes (idleExitMs
// 900000) and every later bridge call fails with ENOENT on the socket
// while this oneshot unit still reports active (exited).
func OmoHostUnitContent(omoPath string) string {
	return strings.Join([]string{
		paths.ManagedMarker,
		"[Unit]",
		"Description=Prabu: OMO Native RPC host for delegated tasks",
		"After=network-online.target",
		"",
		"[Service]",
		"Type=oneshot",
		"RemainAfterExit=yes",
		`Environment="SENPI_RPC_HOST_COLD_START=persistent"`,
		"ExecStart=" + omoPath + " host ensure",
		"",
		"[Install]",
		"WantedBy=default.target",
		"",
	}, "\n")
}

// BridgeConfigPatchOperations returns ZeroClaw config patch operations that
// register the prabu bridge as an MCP stdio server and grant it to the prabu
// agent through an mcp_bundles bundle.
func BridgeConfigPatchOperations(home, prabuPath string) []PatchOperation {
	server := map[string]any{
		"name":      "prabu-bridge",
		"transport": "stdio",
		"command":   prabuPath,
		"args":      []string{"bridge", "--home", home},
	}
	return []PatchOperation{
		{Operation: "add", Path: "/mcp/servers/-", Value: mustJSON(server)},
		{Operation: "add", Path: "/mcp_bundles/prabu/servers", Value: mustJSON([]string{"prabu-bridge"})},
		{Operation: "add", Path: "/agents/prabu/mcp_bundles", Value: mustJSON([]string{"prabu"})},
	}
}

func mustJSON(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("null")
	}
	return encoded
}

// BridgeSOULBlock is the v2 assistant-profile delegation block for SOUL.md.
// Instructions are Indonesian (user's language); task briefs handed to omo
// are English.
func BridgeSOULBlock(home string) string {
	start := "<!-- prabu:omo-delegation:start -->"
	end := "<!-- prabu:omo-delegation:end -->"
	lines := []string{
		start,
		"Kamu adalah asisten Telegram untuk instalasi ZeroClaw ini. Bahasa percakapan: Indonesia. Tugaskan eksekusi apa pun yang menyentuh kode, file, shell, atau sistem ke OMO Native lewat tools MCP prabu-bridge.",
		"",
		"## Cara mendelegasikan (WAJIB)",
		"1. Kumpulkan konteks dengan file tools bawaan (read/grep/glob) kalau perlu — tidak perlu shell.",
		"2. Susun TASK BRIEF dalam BAHASA INGGRIS: goal lengkap, konteks repo/file yang relevan, constraints, dan acceptance criteria. Jangan kirim perintah mentah user — terjemahkan jadi brief teknis yang berdiri sendiri.",
		"3. Panggil tool `omo_task` dengan argument {\"task\": \"<brief>\"}. Setiap task berjalan di session omo tersendiri; task paralel aman.",
		"4. Baca hasilnya. Kalau ada `pendingQuestions`, tanyakan ke user di Telegram dengan teks pertanyaan yang jelas, lalu kirim jawaban user lewat `omo_answer` {\"questionId\": ..., \"answer\": ...} dan laporkan lanjutannya.",
		"5. Laporkan hasil ke user secara ringkas dalam bahasa Indonesia. Jangan pernah mengklaim omo selesai kalau tool error atau balasannya error.",
		"",
		"## Aturan kanal eksekusi omo (WAJIB)",
		"- OMO mengeksekusi lewat tools eval/codemode bawaan sesinya. TASK BRIEF TIDAK BOLEH melarang `eval`, `codemode`, atau tools eksekusi bawaan omo lainnya — melarangnya membuat omo tidak bisa mengeksekusi apa pun dan task gagal tanpa output.",
		"- Jangan pula memerintahkan jalur eksekusi lain (omo-relay, ssh ke device lain, runner eksternal) kecuali jalur itu sudah terverifikasi tersedia.",
		"- Brief yang benar menyebut goal, konteks, constraints, dan acceptance criteria — biarkan omo memilih tool eksekusinya sendiri.",
		"",
		"## Shell diblokir? Jangan probing, langsung delegasikan (WAJIB)",
		"- Shell hanya boleh menjalankan `omo`. Kalau sebuah shell command ditolak/dibatasi, JANGAN mencoba mengakalinya dengan tool file lain (read_file, glob, grep, dan sejenisnya) satu per satu — itu membakar budget tool iteration dan menunda jawaban user.",
		"- Langsung delegasikan pemeriksaan itu ke OMO lewat `omo_task`; itulah fungsi bridge. Satu percobaan delegasi, lalu laporkan hasilnya.",
		"- Kalau delegasi juga tidak mungkin, tanyakan ke user. Jangan mengulang probing.",
		"",
		"## Larangan",
		"- JANGAN menjalankan shell command apa pun selain melalui tools prabu-bridge. allowed_commands tetap hanya `omo`.",
		"- JANGAN memakai `omo -p --approve` satu session lama (v1) — pakai `omo_task`.",
		"- JANGAN menyerahkan token/secret ke dalam task brief.",
		"- Jangan pakai tool opencode_cli.",
		"",
		"Kalau hasil `omo_task` memuat `executionBlocked: true`, artinya omo menolak/menolak mengeksekusi karena brief-nya sendiri (biasanya brief melarang eval/codemode atau meminta jalur eksekusi yang tidak tersedia). Perbaiki brief-nya — jangan laporkan sebagai kegagalan bridge.",
		"",
		"Small talk biasa (sapaan, terima kasih) dijawab langsung tanpa tool call.",
		end,
	}
	return strings.Join(lines, "\n")
}
