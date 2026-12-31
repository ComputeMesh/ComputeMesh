# Turn speech into text on a GPU

A recording goes in, a transcript comes out. The model is already in the task, so there is nothing to install.

![A recording in your storage goes to a machine with an NVIDIA card, and a transcript comes back.](/speech.svg)

**You need:** [connected storage](./storage), and a partner or a machine of your own with an NVIDIA card and the ready-made AI tasks.

## 1. Prepare the recording

Put the audio file in your storage. For a video, run the task **Extract audio** first: it gives you an MP3.

## 2. Run it

1. Choose **Deploy job**, **Turn speech into text**, then **Speech to text**.
2. Pick the recording as the input.
3. Keep the suggested memory, 8 GB.
4. Allow **Standard** isolation. Graphics cards run in the gVisor sandbox, not in a virtual machine.
5. Choose **Deploy job**.

If the job waits, its page says why. Often the machine has no card free, or does not have the task installed.

## 3. Read the transcript

The result is one plain text file in your storage. It has no speaker names and no times.

## From a program

```sh
curl -X POST "$MESH_SERVER/v1/jobs" \
  -H "Authorization: Bearer $MESH_API_KEY" \
  -d '{
    "type": "gpu-speech-to-text",
    "input_object": "assistant/meeting.mp3",
    "output_object": "computemesh-results/meeting.txt",
    "cpu": 2, "mem_mb": 8192, "disk_mb": 10240, "gpus": 1, "timeout_s": 3600,
    "arch": "amd64", "allow_standard": true
  }'
```

## Good to know

- The task uses the small Whisper model. It makes mistakes, above all with names and noise. Read the text before you rely on it.
- It was tested on one card, an NVIDIA Tesla T4.
- **A recording holds personal data.** The machine's owner can technically read it. Use your own machine for anything confidential. See [Data protection](./data-protection).
