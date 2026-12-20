package catalog

import "slices"

// Input support is distinct from generation. In particular a chat model that
// accepts audio or images need not implement transcription or image generation.
func catalogCapabilityTags(f Facts, task string, actions []string) []string {
	var tags []string
	_, descriptive := TaskPresentation(task)
	actions = slices.Concat(actions, descriptive)
	if slices.Contains(f.InputModalities, "image") || f.Vision != nil && *f.Vision {
		tags = append(tags, "image_input")
	}
	if slices.Contains(f.InputModalities, "audio") && !slices.Contains(actions, "audio.transcription") && !slices.Contains(actions, "audio.stt") {
		tags = append(tags, "audio_input")
	}
	if slices.Contains(actions, "audio.generate") || slices.Contains(f.OutputModalities, "audio") && !slices.Contains(actions, "audio.speech") && !slices.Contains(actions, "audio.tts") {
		tags = append(tags, "audio_generation")
	}
	if slices.Contains(actions, "text.rerank") || slices.Contains(actions, "rerank") {
		tags = append(tags, "rerank")
	}
	if slices.Contains(f.InputModalities, "video") {
		tags = append(tags, "video_input")
	}
	if slices.Contains(f.OutputModalities, "image") || slices.Contains(actions, "image.generate") {
		tags = append(tags, "image_generation")
	}
	if slices.Contains(f.OutputModalities, "video") || slices.Contains(actions, "video.generate") {
		tags = append(tags, "video_generation")
	}
	if slices.Contains(actions, "audio.speech") || slices.Contains(actions, "audio.tts") {
		tags = append(tags, "speech_synthesis")
	}
	if slices.Contains(actions, "audio.transcription") || slices.Contains(actions, "audio.stt") {
		tags = append(tags, "speech_recognition")
	}
	return tags
}
