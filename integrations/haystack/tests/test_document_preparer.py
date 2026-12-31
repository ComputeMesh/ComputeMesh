import base64
import io
import json
import threading
import zipfile
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest
from haystack import Document, Pipeline
from haystack.utils import Secret
from haystack_integrations.components.preprocessors.computemesh import ComputeMeshDocumentPreparer
from haystack_integrations.components.preprocessors.computemesh.document_preparer import ComputeMeshError


@pytest.fixture
def server(monkeypatch):
    """A stand-in for ComputeMesh that answers with the states it is given."""
    monkeypatch.setenv("MESH_API_KEY", "cm_test")
    seen = {"states": ["pending", "running", "succeeded"], "calls": [], "job": None, "refuse": 0}
    line = json.dumps(Document(content="hello\u2028there", meta={"file_path": "a.txt"}, embedding=[0.1, 0.2]).to_dict(flatten=False), ensure_ascii=False)

    class Handler(BaseHTTPRequestHandler):
        def reply(self, code, body):
            self.send_response(code)
            self.end_headers()
            self.wfile.write(body.encode())

        def do_POST(self):
            body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
            seen["calls"].append((self.path, self.headers.get("Authorization")))
            if self.path == "/v1/jobs":
                seen["job"] = json.loads(body)
                return self.reply(402, "not enough credit") if seen["refuse"] else self.reply(200, '{"id": 7}')
            self.reply(200, "")

        def do_GET(self):
            seen["calls"].append((self.path, self.headers.get("Authorization")))
            if self.path == "/result":
                return self.reply(200, line + "\n")
            state = seen["states"].pop(0) if len(seen["states"]) > 1 else seen["states"][0]
            if state == "down":
                return self.reply(502, "restarting")
            self.reply(200, json.dumps({"id": 7, "state": state, "output_url": "/result" if state == "succeeded" else ""}))

        def log_message(self, *_):
            pass

    web = HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=web.serve_forever, daemon=True).start()
    seen["url"] = f"http://127.0.0.1:{web.server_port}"
    yield seen
    web.shutdown()


def preparer(server, **more):
    return ComputeMeshDocumentPreparer(server=server["url"], poll_s=0.01, **more)


def test_files_become_documents(server, tmp_path):
    for folder in ("one", "two"):
        (tmp_path / folder).mkdir()
        (tmp_path / folder / "a.txt").write_text(folder)
    server["states"] = ["pending", "down", "succeeded"]  # a short outage is no failure
    result = preparer(server, words=50, overlap=5).run(sources=[tmp_path / "one" / "a.txt", str(tmp_path / "two" / "a.txt")])
    assert result["job_id"] == 7
    [doc] = result["documents"]
    assert (doc.content, doc.meta["file_path"], doc.embedding) == ("hello\u2028there", "a.txt", [0.1, 0.2])
    assert server["job"]["type"] == "haystack" and server["job"]["env"] == ["WORDS=50", "OVERLAP=5"]
    names = zipfile.ZipFile(io.BytesIO(base64.b64decode(server["job"]["input"]))).namelist()
    assert names == ["a.txt", "a-2.txt"]
    assert ("/v1/jobs", "Bearer cm_test") in server["calls"]
    assert ("/result", None) in server["calls"]  # the key stays with the server


def test_files_in_storage(server):
    preparer(server).run(input_object="in/docs.zip", output_object="out/docs.jsonl")
    assert server["job"]["input_object"] == "in/docs.zip" and "input" not in server["job"]


@pytest.mark.parametrize("args", [{}, {"sources": ["a"], "input_object": "b", "output_object": "c"}, {"input_object": "b"}])
def test_wrong_input(server, args):
    with pytest.raises(ValueError):
        preparer(server).run(**args)
    assert not server["calls"]


def test_a_failed_job(server):
    server["states"] = ["running", "failed"]
    with pytest.raises(ComputeMeshError, match="job 7 failed"):
        preparer(server).run(input_object="a", output_object="b")
    assert not any("cancel" in path for path, _ in server["calls"])


def test_waiting_too_long_cancels(server):
    server["states"] = ["pending"]
    with pytest.raises(ComputeMeshError, match="not finished"):
        preparer(server, wait_s=0.1).run(input_object="a", output_object="b")
    assert ("/v1/jobs/7/cancel", "Bearer cm_test") in server["calls"]


def test_a_refused_job(server):
    server["refuse"] = 1
    with pytest.raises(ComputeMeshError, match="402: not enough credit"):
        preparer(server).run(input_object="a", output_object="b")


def test_settings():
    with pytest.raises(ValueError, match="https"):
        ComputeMeshDocumentPreparer(server="http://example.com")
    with pytest.raises(ValueError, match="overlap"):
        ComputeMeshDocumentPreparer(words=10, overlap=10)
    with pytest.raises(ValueError):  # a key written in the code cannot be saved by accident
        ComputeMeshDocumentPreparer(api_key=Secret.from_token("cm_secret")).to_dict()


def test_saved_pipeline(monkeypatch):
    monkeypatch.setenv("MESH_API_KEY", "cm_test")
    p = Pipeline()
    p.add_component("prepare", ComputeMeshDocumentPreparer(words=99, country="DE"))
    text = p.dumps()
    assert "cm_test" not in text
    again = Pipeline.loads(text).get_component("prepare")
    assert (again.words, again.country, again.api_key.resolve_value()) == (99, "DE", "cm_test")
