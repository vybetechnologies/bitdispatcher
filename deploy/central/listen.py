"""Decode a bounded live Opus stream in memory. Never persist audio or text."""
import ctypes as c
import json
import threading

_lock = threading.Lock()
_model = None

def bind(lib, name, result, *args):
    fn = getattr(lib, name)
    fn.restype, fn.argtypes = result, args
    return fn

def recognize(frames,grammar=None,cues=None):
    global _model
    with _lock:
        ptr, num, data = c.c_void_p, c.c_int, c.c_char_p
        opus = c.CDLL('libopus.so.0')
        vosk = c.CDLL('/opt/las-voice/vosk/libvosk.so')
        if not _model:
            bind(vosk,'vosk_set_log_level',None,num)(-1)
            model = bind(vosk,'vosk_model_new',ptr,data)(b'/opt/las-voice/vosk-model-small-en-us-0.15')
            if not model:
                raise RuntimeError('speech model unavailable')
            _model = (vosk, model)
        decoder = bind(opus,'opus_decoder_create',ptr,num,num,ptr)(16000,1,None)
        if not decoder:
            raise RuntimeError('Opus unavailable')
        rec = None
        try:
            if grammar:
                rec = bind(vosk,'vosk_recognizer_new_grm',ptr,ptr,c.c_float,data)(
                    _model[1],16000,json.dumps(grammar).encode())
            else:
                rec = bind(vosk,'vosk_recognizer_new',ptr,ptr,c.c_float)(_model[1],16000)
            if not rec:
                raise RuntimeError('speech recognizer unavailable')
            bind(vosk,'vosk_recognizer_set_words',None,ptr,num)(rec,1)
            decode = bind(opus,'opus_decode',num,ptr,data,num,ptr,num,num)
            pcm = c.create_string_buffer(3840)
            samples = bytearray()
            for packet in frames:
                n = decode(decoder,packet,len(packet),pcm,1920,0)
                if n<=0 or len(samples)+2*n>3840000:
                    return '',0
                samples.extend(pcm.raw[:2*n])
            if bind(vosk,'vosk_recognizer_accept_waveform',num,ptr,data,num)(rec,bytes(samples),len(samples))<0:
                return '',0
            result = json.loads(bind(vosk,'vosk_recognizer_final_result',data,ptr)(rec))
            if cues is not None and len(samples)>=64000:
                # 50 ms peak envelope and pace are cues for a question only.
                audio=memoryview(samples).cast('h')
                peaks=[max(map(abs,audio[i:i+800])) for i in range(0,len(audio),800)]
                count=len(result.get('result',[]))
                cues['strain']=count*32000/len(samples)>3.8 and sum(p>27000 for p in peaks)>=6 and min(peaks)<1200
            return result.get('text',''),min((w['conf'] for w in result.get('result',[])),default=0)
        finally:
            if rec:
                bind(vosk,'vosk_recognizer_free',None,ptr)(rec)
            bind(opus,'opus_decoder_destroy',None,ptr)(decoder)
