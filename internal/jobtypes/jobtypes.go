// Package jobtypes lists the ready-made jobs the operator has approved.
package jobtypes

// Image is built locally by tools/install.sh. Publish it and pin its digest
// before offering these types to other people's machines.
const Image = "mesh.local/tools:v2"

// ExtraImage adds more types on top of Image.
const ExtraImage = "mesh.local/tools-extra:v1"

// DataImage runs SQL on files.
const DataImage = "mesh.local/data:v1"

// HaystackImage prepares documents for Haystack, on top of Image.
const HaystackImage = "mesh.local/haystack:v1"

// SQL is the type that needs a query in the variable SQL.
const SQL = "sql"

var extra = map[string]bool{"search": true, "duplicates": true, "redact": true, "ocr-zip": true, "pdf-pages": true, "resize-zip": true, "audio-mp3": true}

// NotebookImage holds JupyterLab.
const NotebookImage = "mesh.local/notebook:v1"

const notebook = "mkdir -p /tmp/work && cd /tmp/work && { [ ! -s /in/input ] || cp /in/input ./input; } && " +
	"exec jupyter lab --ip=127.0.0.1 --port=8888 --no-browser --IdentityProvider.token= " +
	"--ServerApp.password= --ServerApp.allow_remote_access=True --ServerApp.root_dir=/tmp/work"

// GPUImage is built on the GPU machine itself from tools/gpu.
const GPUImage = "mesh.local/gpu:v1"

type Type struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Accept  string `json:"accept"` // file types offered by the dashboard
	Command string `json:"-"`
	MemMB   int    `json:"mem_mb"` // the least it needs
	GPUs    int    `json:"gpus"`
	Port    int    `json:"port,omitempty"` // a web app listens here until the job ends
}

// ImageName is the image the type runs in.
func (t Type) ImageName() string {
	if t.GPUs > 0 {
		return GPUImage
	}
	if t.Port > 0 {
		return NotebookImage
	}
	if t.ID == SQL {
		return DataImage
	}
	if t.ID == "haystack" {
		return HaystackImage
	}
	if extra[t.ID] {
		return ExtraImage
	}
	return Image
}

var All = []Type{
	{"embeddings", "Text embeddings (one text per line)", ".txt", "python /embed.py", 1024, 0, 0},
	{"pdf-text", "Extract text from a PDF", ".pdf", "pdftotext -layout /in/input /out/result", 512, 0, 0},
	{"ocr", "Read text from an image (OCR, English)", ".png,.jpg,.jpeg,.tif,.tiff", "tesseract /in/input stdout > /out/result", 1024, 0, 0},
	{"python", "Run a Python script (.py, or .zip with __main__.py)", ".py,.zip",
		// A script may write /out/result itself; otherwise its output is the result.
		"python /in/input > /out/stdout; s=$?; cat /out/stdout; [ $s = 0 ] && { [ -e /out/result ] || cp /out/stdout /out/result; }", 1024, 0, 0},
	{"csv-to-jsonl", "Clean a CSV and convert to JSON Lines", ".csv", "python /tools.py csv2jsonl", 512, 0, 0},
	{SQL, "Run SQL on a file (CSV, Parquet, JSON, or a zip of them)", ".csv,.tsv,.json,.jsonl,.ndjson,.parquet,.zip", "python /sql.py", 1024, 0, 0},
	{"classify", "Classify text (line 1: labels, then one text per line)", ".txt", "python /tools.py classify", 1024, 0, 0},
	{"evaluate", "Compare model outputs (JSONL: expected, actual)", ".jsonl", "python /tools.py evaluate", 1024, 0, 0},
	{"search", "Search documents by meaning (line 1: question)", ".txt", "python /more.py search", 1024, 0, 0},
	{"haystack", "Prepare documents for Haystack (a zip of PDF, Word, Markdown or text files, or one of them)", ".zip,.pdf,.docx,.md,.txt", "python /index.py", 2048, 0, 0},
	{"duplicates", "Find similar lines", ".txt", "python /more.py duplicates", 1024, 0, 0},
	{"redact", "Hide emails, phone numbers, cards and IBANs", ".txt,.csv,.jsonl,.log", "python /more.py redact", 512, 0, 0},
	{"ocr-zip", "Read text from many images (zip, English)", ".zip", "python /more.py ocr-zip", 1024, 0, 0},
	{"pdf-pages", "Turn a PDF into page images", ".pdf", "python /more.py pdf-pages", 1024, 0, 0},
	{"resize-zip", "Resize many images (zip)", ".zip", "python /more.py resize-zip", 1024, 0, 0},
	{"audio-mp3", "Extract audio as MP3", "video/*,audio/*", "ffmpeg -loglevel error -i /in/input -vn -c:a libmp3lame -q:a 4 -f mp3 /out/result", 512, 0, 0},
	{"video-720p", "Convert video to 720p MP4", "video/*", "ffmpeg -loglevel error -i /in/input -vf scale=-2:720 -c:v libx264 -preset veryfast -c:a aac -f mp4 /out/result", 1536, 0, 0},
	{"gpu-speech-to-text", "GPU: speech to text", "audio/*", "python /gpu.py transcribe", 8192, 1, 0},
	{"gpu-generate", "GPU: answer prompts with a small LLM", ".txt", "python /gpu.py generate", 8192, 1, 0},
	{"gpu-video-720p", "GPU: video to 720p MP4", "video/*", "ffmpeg -loglevel error -i /in/input -vf scale=-2:720 -c:v h264_nvenc -c:a aac -f mp4 /out/result", 4096, 1, 0},
	{"notebook", "Notebook (JupyterLab)", "", notebook, 1024, 0, 8888},
}

func Find(id string) (Type, bool) {
	for _, t := range All {
		if t.ID == id {
			return t, true
		}
	}
	return Type{}, false
}
