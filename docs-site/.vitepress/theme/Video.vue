<script setup>
import { ref } from "vue";
// YouTube is loaded only when someone asks for the video.
const playing = ref(false);
</script>

<template>
  <figure class="watch">
    <iframe v-if="playing" src="https://www.youtube-nocookie.com/embed/jFyblS-k2bs?autoplay=1" title="What is ComputeMesh?"
      allow="autoplay; encrypted-media; picture-in-picture; fullscreen" referrerpolicy="strict-origin-when-cross-origin"></iframe>
    <button v-else type="button" @click="playing = true">
      <img src="/video.jpg" alt="Play the video: What is ComputeMesh? (80 seconds)">
    </button>
    <figcaption>Playing loads YouTube, which receives your IP address and may set cookies. <a href="https://youtu.be/jFyblS-k2bs" target="_blank" rel="noopener noreferrer">Watch on YouTube</a></figcaption>
  </figure>
</template>
