"""Reads, splits and embeds files as one job on a ComputeMesh machine."""
import base64
import io
import json
import time
import zipfile
from pathlib import Path
from typing import Any

import httpx
from haystack import Document, component, default_from_dict, default_to_dict
from haystack.utils import Secret

MODEL = "BAAI/bge-small-en-v1.5"  # what the job embeds with; embed questions with the same one
MOST = 100 * 1024 * 1024  # bytes a server takes with a request


class ComputeMeshError(RuntimeError):
    """The job could not be started, failed, or took too long."""


@component
class ComputeMeshDocumentPreparer:
    """
    Turns PDF, Word, Markdown and text files into Haystack documents with embeddings.

    The work runs as one job on a machine that your company may use. Pass `sources` to
    send files with the request (self-hosted servers), or `input_object` and
    `output_object` to use files in the storage connected to ComputeMesh.

    The owner of the machine can technically read the files. For confidential ones,
    choose a machine of your own with `node_id`.
    """

    def __init__(
        self,
        server: str = "https://computemesh.io",
        api_key: Secret = Secret.from_env_var("MESH_API_KEY"),
        words: int = 200,
        overlap: int = 20,
        cpu: int = 2,
        mem_mb: int = 2048,
        disk_mb: int = 2048,
        timeout_s: int = 3600,
        wait_s: int = 7200,
        arch: str = "amd64",
        node_id: int = 0,
        max_price: int = 0,
        country: str = "",
        allow_standard: bool = False,
        poll_s: float = 5.0,
    ):
        """
        :param server: Address of the ComputeMesh server. It must use HTTPS, except on this computer.
        :param api_key: Access key with the role Jobs.
        :param words: Words in one passage.
        :param overlap: Words that two passages share.
        :param timeout_s: Time limit of the job itself.
        :param wait_s: Longest time to wait, with the time until a machine is free. Then the job is cancelled.
        :param node_id: Run on this machine only. 0 is any that fits.
        :param max_price: Highest price per hour, in millionths of a euro. 0 is any.
        :param country: Two-letter code, to run only there.
        :param allow_standard: Also allow partners' machines with gVisor instead of virtual machines.
        """
        url = httpx.URL(server)
        if url.scheme != "https" and url.host not in ("localhost", "127.0.0.1", "::1"):
            raise ValueError("the server's address must start with https://")
        if not 0 <= overlap < words:
            raise ValueError("overlap must be smaller than words")
        self.server, self.api_key, self.words, self.overlap = server.rstrip("/"), api_key, words, overlap
        self.cpu, self.mem_mb, self.disk_mb, self.timeout_s, self.wait_s = cpu, mem_mb, disk_mb, timeout_s, wait_s
        self.arch, self.node_id, self.max_price, self.country = arch, node_id, max_price, country
        self.allow_standard, self.poll_s = allow_standard, poll_s

    def to_dict(self) -> dict[str, Any]:
        """For saving a pipeline. The key itself is never saved."""
        settings = {k: v for k, v in vars(self).items() if not k.startswith("_") and k != "api_key"}
        return default_to_dict(self, api_key=self.api_key.to_dict(), **settings)

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> "ComputeMeshDocumentPreparer":
        key = data["init_parameters"].get("api_key")
        if isinstance(key, dict):
            data["init_parameters"]["api_key"] = Secret.from_dict(key)
        return default_from_dict(cls, data)

    @component.output_types(documents=list[Document], job_id=int)
    def run(self, sources: list[str | Path] | None = None, input_object: str = "", output_object: str = "") -> dict[str, Any]:
        """
        :param sources: Files to send with the request, 100 MB together at most.
        :param input_object: Instead: a file in the connected storage, a zip of files or one file.
        :param output_object: Where the result goes in that storage.
        :returns: `documents` with embeddings, ready for a document store, and the `job_id`.
        """
        if bool(sources) == bool(input_object):
            raise ValueError("pass either sources or input_object")
        if input_object and not output_object:
            raise ValueError("output_object must say where the result goes")
        job = {"name": "Haystack documents", "type": "haystack", "env": [f"WORDS={self.words}", f"OVERLAP={self.overlap}"],
               "cpu": self.cpu, "mem_mb": self.mem_mb, "disk_mb": self.disk_mb, "timeout_s": self.timeout_s, "arch": self.arch,
               "node_id": self.node_id, "max_price": self.max_price, "country": self.country, "allow_standard": self.allow_standard}
        if sources:
            job["input"] = base64.b64encode(pack(sources)).decode()
        else:
            job |= {"input_object": input_object, "output_object": output_object}
        headers = {"Authorization": f"Bearer {self.api_key.resolve_value()}"}
        with httpx.Client(base_url=self.server, headers=headers, timeout=60) as api:
            number = check(api.post("/v1/jobs", json=job, timeout=600)).json()["id"]
            link = self._wait(api, number)
        # The link gives access by itself, so the key is not sent along. It may point to the server or to the storage.
        lines = check(httpx.get(httpx.URL(self.server).join(link), timeout=600)).content.decode("utf-8").split("\n")
        return {"documents": [Document.from_dict(json.loads(line)) for line in lines if line], "job_id": number}

    def _wait(self, api: httpx.Client, number: int) -> str:
        end, job = time.monotonic() + self.wait_s, {}
        try:
            while time.monotonic() < end:
                try:
                    answer = api.get(f"/v1/jobs/{number}")
                except httpx.TransportError:  # the job goes on without us
                    answer = None
                if answer is not None and answer.status_code < 500:
                    job = check(answer).json()
                    if job["state"] == "succeeded":
                        if not job.get("output_url"):
                            raise ComputeMeshError(f"job {number} has no result that can be fetched")
                        return job["output_url"]
                    if job["state"] in ("failed", "cancelled"):
                        raise ComputeMeshError(f"job {number} {job['state']}. Its page on {self.server} shows why")
                time.sleep(self.poll_s)
            raise ComputeMeshError(f"job {number} was not finished after {self.wait_s} seconds. {job.get('waiting', '')}".strip())
        except BaseException:
            # Nobody waits for it any more, so do not pay for it. This also covers Ctrl+C.
            if job.get("state") not in ("succeeded", "failed", "cancelled"):
                try:
                    api.post(f"/v1/jobs/{number}/cancel")
                except httpx.HTTPError:
                    pass
            raise


def pack(sources: list[str | Path]) -> bytes:
    """Zips files under their own names; two with the same name both stay."""
    buffer, used = io.BytesIO(), set()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as z:
        for source in map(Path, sources):
            name, n = source.name, 2
            while name in used:
                name, n = f"{source.stem}-{n}{source.suffix}", n + 1
            used.add(name)
            z.write(source, name)
    if buffer.tell() > MOST:
        raise ValueError("the files are larger than 100 MB together: put them in your storage and use input_object")
    return buffer.getvalue()


def check(answer: httpx.Response) -> httpx.Response:
    if answer.is_error:
        raise ComputeMeshError(f"the server answered {answer.status_code}: {answer.text.strip()[:300]}")
    return answer
