"""LAS Central • Zello Work channel connector. Assigned officer clips retained by CAD."""
import asyncio
import base64
import ctypes as ct
import io
import json
import logging
import os
import re
import struct
import subprocess
import time
import urllib.request
import uuid
import wave

DIGITS = 'zero one two three four five six seven eight nine'.split()
SMALL = DIGITS + 'ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen'.split()
TENS = ['', ''] + 'twenty thirty forty fifty sixty seventy eighty ninety'.split()
SPOKEN = {}
for i in range(1, 101):
    value = str(i).zfill(2)
    spoken = (SMALL[i] if i < 20 else
              'one hundred' if i == 100 else
              TENS[i//10] + (' '+DIGITS[i%10] if i%10 else ''))
    for form in [str(i), value, spoken, ' '.join(DIGITS[int(n)] for n in value)]:
        SPOKEN[form] = '10-'+value
    if i < 10:
        SPOKEN['oh '+DIGITS[i]] = '10-'+value
SPOKEN['one thousand'] = SPOKEN['1000'] = '10-1000'
PLAIN = {'en route':'10-77','enroute':'10-77','on scene':'10-97',
         'available':'10-08','repeat':'10-09','status check okay':'10-99',
         'requesting backup':'10-55','emergency':'10-57','officer down':'10-31',
         'request supervisor':'10-45','out of service':'10-07'}
STATUS_ACTIONS={'10-08':'in service','10-07':'out of service','10-77':'en route',
                '10-97':'on scene','10-04':'acknowledge','10-10':'meal break','10-99':'status check okay'}
PLAIN.update({v:k for k,v in STATUS_ACTIONS.items()})
PLAIN.update({'back in service':'10-08','in route':'10-77','arrived on scene':'10-97',
              'acknowledged':'10-04','copy':'10-04','on location':'10-97','off duty':'10-07'})
STATUS_PREFIXES=('show me','show me as','mark me','mark me as','put me','put me back','i am','i m')
STATUS_PHRASES={phrase:code for phrase,code in PLAIN.items() if code in STATUS_ACTIONS}
for phrase,value in SPOKEN.items():
    if value in STATUS_ACTIONS:
        for prefix in ('ten ','10 '):STATUS_PHRASES[prefix+phrase]=value
        if phrase.isdigit():STATUS_PHRASES['10'+phrase]=value
STATUS_PHRASES.update({'ten ate':'10-08','ten for':'10-04','ten oh eight':'10-08'})

def status_intent(words):
    text=' '.join(re.sub('[^a-z0-9 ]',' ',words.lower()).split())
    body=text.removeprefix('central ').removesuffix(' central').removesuffix(' over').removesuffix(' please')
    body=re.sub(r'^(?:hey |please |can you |could you |would you |go ahead and )+','',body)
    body=re.sub(r' (?:now|please|thanks|for me)$','',body)
    for prefix in sorted(STATUS_PREFIXES,key=len,reverse=True):
        if body.startswith(prefix+' '):
            body=body[len(prefix)+1:]
            break
    return STATUS_PHRASES.get(body) or {'heading to the call':'10-77','on my way':'10-77','just arrived':'10-97','here on scene':'10-97','ready for calls':'10-08','back available':'10-08','going off duty':'10-07'}.get(body)

ALPHABET='alpha bravo charlie delta echo foxtrot golf hotel india juliett kilo lima mike november oscar papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu'.split()
def parse_identity(transcript):
    text=' '.join(re.sub(r'[^a-z0-9 ]',' ',transcript.lower()).split())
    text=text.replace('alfa ','alpha ').replace('juliet ','juliett ').replace('x ray ','xray ')
    # Accept a full LAS radio identifier on either side of the wake word.
    text=text.replace('twelve ','12 ').replace('one two ','12 ',1)
    text=re.sub(r'^(central )?12 ([a-z]+) (?:nineteen|19) (?:oh |zero |0)(one|two|three|four|five|six|seven|eight|nine|zero|[0-9]) ',
                lambda m:(m[1] or '')+'12 '+m[2]+' 190'+(m[3] if m[3].isdigit() else str(DIGITS.index(m[3])))+' ',text)
    m=re.fullmatch(r'(central )?12 ([a-z]+) ((?:[0-9]{4}|(?:[a-z]+ ){3}[a-z]+)) (central )?(.+)',text)
    if not m or bool(m[1])==bool(m[4]) or m[2] not in ALPHABET:
        return transcript,''
    digits=m[3]
    if not digits.isdigit():
        parts=digits.replace('oh ','zero ').split()
        if not all(v in DIGITS for v in parts):return transcript,''
        digits=''.join(str(DIGITS.index(v)) for v in parts)
    return 'central '+m[5], '12-'+chr(65+ALPHABET.index(m[2]))+'-'+digits

PREVIEW_GRAMMAR=['code four','central code four','[unk]','central radio check','central my status','central unit status',
                 'central what is my status','central status','central my assignment',
                 'central read back my assignment','central what is my assignment',
                 'central correct time','central what time is it','central ten four',
                 'central run person','central run plate','central close routine call',
                 'central add note','central confirm update','central confirm check']+[
                 'central '+p for p in PLAIN]+['central ten '+p for p in SPOKEN if not any(c.isdigit() for c in p)]

PREVIEW_GRAMMAR.extend(['central confirm status','confirm status','central cancel status','cancel status'])
PREVIEW_GRAMMAR.extend([prefix+phrase for phrase in STATUS_PHRASES if not any(c.isdigit() for c in phrase)
                        for prefix in ('','show me ','central show me ','central mark me ','central put me ')])

def dispatch_request(words,confidence):
    if not .90<=confidence<=1:return None
    phrase=' '.join(re.sub('[^a-z0-9 ]',' ',words.lower()).split())
    if phrase in ('central give me the picture','central give me the incident picture','central what s the picture','central brief me','central situation update'):return 'desk-picture',''
    actions={'central status':'desk-status','central what is my status':'desk-status',
             'central what is my assignment':'desk-assignment','central my status':'desk-status','central unit status':'desk-status',
             'central my assignment':'desk-assignment','central read back my assignment':'desk-assignment',
             'central close routine call':'desk-close','central confirm update':'desk-confirm',
             'central cancel update':'desk-cancel'}
    if phrase in actions:return actions[phrase],''
    note=re.fullmatch(r'central[,.]? +add note[,:]? +(.{1,180})',words,re.I)
    if note:return 'desk-note',note[1]
    return None

MONTHS='january february march april may june july august september october november december'.split()
ORDINALS='first second third fourth fifth sixth seventh eighth ninth tenth eleventh twelfth thirteenth fourteenth fifteenth sixteenth seventeenth eighteenth nineteenth twentieth'.split()
NUMBERS={s:i for i,s in enumerate(SMALL)}
NUMBERS.update({'oh':0})
for i in range(20,100):
    NUMBERS[TENS[i//10]+(' '+DIGITS[i%10] if i%10 else '')]=i

def spoken_date(parts):
    if not parts or parts[0] not in MONTHS:return None
    month=MONTHS.index(parts[0])+1
    rest=parts[1:]
    if rest[:1]==['the']:rest=rest[1:]
    for size in (1,2):
        day=' '.join(rest[:size])
        if day in ORDINALS:d=ORDINALS.index(day)+1
        elif day=='thirtieth':d=30
        elif size==2 and len(rest)>1 and rest[0] in ('twenty','thirty') and rest[1] in ORDINALS[:9]:
            d=NUMBERS[rest[0]]+ORDINALS.index(rest[1])+1
        elif re.fullmatch(r'\d{1,2}(st|nd|rd|th)?',day):d=int(re.match(r'\d+',day)[0])
        else:d=NUMBERS.get(day,0)
        if not 1<=d<=31:continue
        year=rest[size:]
        if year[:2]==['two','thousand']:
            tail=year[2:]
            if tail[:1]==['and']:tail=tail[1:]
            y=2000+NUMBERS.get(' '.join(tail),-2000) if tail else 2000
        elif year[:1] in (['nineteen'],['twenty']):
            tail=year[1:]
            if tail[:1] in (['oh'],['zero']):tail=tail[1:]
            y=NUMBERS[year[0]]*100+NUMBERS.get(' '.join(tail),-2000)
        else:
            digits=''.join(str(NUMBERS.get(p,p)) for p in year)
            if not digits.isdigit() or len(digits)!=4:continue
            y=int(digits)
        if 1900<=y<=2099:return [str(y),str(month),str(d)]
    return None

def person_followup(words):
    text=' '.join(re.sub('[^a-z0-9 ]',' ',words.lower()).split())
    text=re.sub(r'^(?:central )?(?:run |check )?(?:a )?(?:person |name is |name )?', '',text)
    text=re.sub(r' (?:date of birth|birth date|d o b|dob|born)(?: is)? ', ' ',text)
    tokens=text.split()
    for i in range(2,min(len(tokens),5)):
        if not all(w.isalpha() and len(w)<=30 for w in tokens[:i]):continue
        date=birth_date(' '.join(tokens[i:]))
        if date:return 'records-start',dict(kind='person',name=' '.join(tokens[:i]),dob=date)
    if birth_date(text) or not text:return 'retry-name',{}
    return 'retry-date',{}

def birth_date(text):
    from datetime import date
    parts=text.split()
    parts=spoken_date(parts) or parts
    try:
        if len(parts)==3 and all(p.isdigit() for p in parts):
            if len(parts[0])==4:y,m,d=parts
            elif len(parts[2])==4:m,d,y=parts
            else:return None
        else:
            digits=''.join(str(DIGITS.index(p)) if p in DIGITS else '0' if p=='oh' else p for p in parts)
            if not digits.isdigit() or len(digits)!=8:return None
            if digits[:2] in ('19','20'):y,m,d=digits[:4],digits[4:6],digits[6:]
            else:m,d,y=digits[:2],digits[2:4],digits[4:]
        dob=date(int(y),int(m),int(d))
        if 1900<=dob.year and dob<=date.today():return dob.isoformat()
    except ValueError:pass
    return None

def record_request(words,confidence):
    if not .92<=confidence<=1:return None
    text=' '.join(re.sub('[^a-z0-9 ]',' ',words.lower()).split())
    text=re.sub(r'^central (?:can you |please )?(?:run|check) (?:a |the )?', 'central run ',text)
    if text in ('central run person','central person','central run name','central person check','central run someone','central run a person','central run somebody'):return 'records-person',{}
    if text in ('central run plate','central run vehicle','central run tag','central ten twenty eight','central 10 28'):return 'records-plate',{}
    if text in ('central records','central records check'):return 'records-help',{}
    if text in ('central confirm check','central confirmed check','central confirm'):return 'records-confirm',{}
    if text in ('central cancel check','central cancel'):return 'records-cancel',{}
    m=re.fullmatch(r'central (?:run )?(?:person |name )?([a-z ]+) (?:date of birth|birth date|d o b|dob|born) (.+)',text)
    if m:
        dob=birth_date(m[2])
        if dob:return 'records-start',dict(kind='person',name=m[1],dob=dob)
        return None
    m=re.fullmatch(r'central (?:run|10 28|ten twenty eight) (?:(?:license )?plate |tag )?(north dakota|minnesota|nd|mn) (?:(?:license )?plate |tag )?(.+)',text)
    if not m:return None
    plate=''
    tokens=m[2].replace('x ray','xray').split()
    if len(tokens)==1 and re.fullmatch('[a-z0-9]{2,10}',tokens[0]) and any(x.isdigit() for x in tokens[0]):
        tokens=list(tokens[0])
    for token in tokens:
        token={'alfa':'alpha','juliet':'juliett','oh':'zero'}.get(token,token)
        if token in ALPHABET:plate+=chr(65+ALPHABET.index(token))
        elif token in DIGITS:plate+=str(DIGITS.index(token))
        elif token.isdigit() or len(token)==1:plate+=token.upper()
        else:return None
    state='ND' if m[1] in ('nd','north dakota') else 'MN'
    return 'records-start',dict(kind='vehicle',state=state,plate=plate)

def interpret(words):
    """Infer a question or proposal from the whole utterance, never write CAD here."""
    body=' '.join(re.findall('[a-z0-9]+',words.lower())).removeprefix('central ')
    tokens=set(body.split())
    if body in ('my status','status','unit status'):return 'desk-status'
    if body in ('my assignment','assignment'):return 'desk-assignment'
    if tokens.intersection(('emergency','mayday','help','weapon','shots','down','backup','danger','injured')):
        return None
    if re.search(r'\b(?:repeat|say again|come again|missed that|didn t catch|ten nine|10 0?9)\b',body):
        return '10-09'
    if tokens.intersection(('not','never','negative','cancel','no','don','was','wasn','if','later','tomorrow','when','will','before','after')):
        return None
    person=bool(tokens & {'name','person','guy','individual','subject','someone','somebody','lady','man','woman'})
    vehicle=bool(tokens & {'car','plate','plates','tag','tags','vehicle','license','registration'})
    if tokens & {'run','check','lookup','look','looking','search','identify','records','trace'}:
        if person and vehicle:return 'ask-record'
        if person:return 'records-person'
        if vehicle:return 'records-plate'
        if tokens & {'run','lookup','search','records'}:return 'ask-record'
    if tokens & {'assignment','assigned','address','location','destination','headed','call'} and tokens & {'which','where','what','give','read','remind','send'}:
        return 'desk-assignment'
    if tokens & {'status','show','showing','listed','marked','have'} and tokens & {'what','how','current','currently','read'}:
        return 'desk-status'
    if tokens & {'time','clock'} and tokens & {'what','give','current','tell'}:return '10-36'
    if re.search(r'\b(?:hear me|copy me|how do i sound|radio test|how am i coming through)\b',body):return '10-02'
    if tokens & {'he','she','they','them','his','her','youre','their','unit','officer'}:return None
    proposals=set()
    if tokens & {'arrived','arriving'} or re.search(r'\b(?:on|at|made it to|pulled up to) (?:the )?(?:scene|site|location|address|property|call)\b',body):
        proposals.add('10-97')
    if tokens & {'heading','headed','responding','enroute','rolling'} or re.search(r'\b(?:my way|en route|in route|going to the call)\b',body):
        proposals.add('10-77')
    if re.search(r'\b(?:out of service|off duty|signing off|unavailable|done for the (?:night|day)|ending my shift)\b',body):
        proposals.add('10-07')
    if re.search(r'\b(?:in service|on duty|available|starting my shift|back on patrol|ready for (?:a |another |the next )?calls?)\b',body):
        proposals.add('10-08')
    if len(proposals)==1:return 'status-offer-'+proposals.pop()
    if proposals or tokens & {'status','service','duty','mark','show'}:return 'ask-status'
    if tokens & {'call','assignment','incident'}:return 'ask-call'
    return None

QUESTIONS={'ask-record':'Ten nine. A person or a plate?',
           'ask-status':'Ten nine. What status should I show you?',
           'ask-call':'Ten nine. Do you need the assignment or have an update?',
           'ask-repeat':'Ten nine.'}

def panic_code(words):
    if words.lower().strip()=='central may day':return '10-57'
    body=' '.join(re.findall('[a-z0-9]+',words.lower())).removeprefix('central ')
    if re.search(r'\b(test|testing|training|drill|simulation|no|not|cancel|false|accidental|practice|reset|check|never|clear|ignore)\b',body):
        return None
    if re.fullmatch(r'(?:officer down|(?:ten|10) (?:31|thirty one)|1031)(?: at .+)?',body):
        return '10-31'
    if re.fullmatch(r'(?:(?:activate |initiate |send )?panic(?: alarm| alert| button)?|mayday(?: mayday){0,2}|emergency(?: emergency){0,2}|(?:ten|10) (?:57|fifty seven)|1057)(?: at .+)?',body):
        return '10-57'
    return None

PREVIEW_GRAMMAR.extend([pre+word for pre in ('','central ') for word in
    ('panic','panic alert','activate panic','mayday','officer down','emergency','ten fifty seven','ten thirty one')])

def command(transcript, confidence):
    text = ' '.join(re.sub(r'[^a-z0-9 ]',' ',transcript.lower()).split())
    if not text.startswith('central '):
        return None
    text = text[8:]
    urgent=panic_code(text)
    if urgent:return urgent if confidence>=.75 else 'unclear'
    if re.search(r'\b(test|testing|training|drill|simulation|no|not|cancel|false|practice|reset|ignore)\b',text):return 'unclear'
    if re.search(r'\b(officer down|mayday|emergency|(?:10|ten) (?:31|57|thirty one|fifty seven))\b',text):
        if confidence<0.75:return 'unclear'
        return '10-31' if re.search(r'\b(officer down|31|thirty one)\b',text) else '10-57'
    if confidence<0.88:
        return 'unclear'
    if text in ('10 2','10 02','ten 2','ten two','ten too','ten to','radio check'):
        return '10-02'
    status=status_intent(text)
    if status:return status
    if text in PLAIN:
        return PLAIN[text]
    if re.fullmatch(r'10\d{2,4}',text):
        text = '10 '+text[2:]
    match = re.fullmatch(r'(?:ten|10) (.+)',text)
    return SPOKEN.get(match[1],'unclear') if match else 'unclear'

STATUS_WORDS = {
    'available':'Available', 'dispatched':'Dispatched', 'enroute':'En route',
    'onscene':'On scene', 'transporting':'Transporting', 'atdestination':'At destination',
    'markout':'Marked out', 'oos':'Out of service',
}

def radio_words(text):
    # Match only a CAD unit prefix, never plates, incident numbers or names.
    m = re.match(r'^one two ([A-Za-z-]+) one nine ([a-z]+) ([a-z]+), Central[.] (.+)$',text)
    if not m or m[1].lower().replace('-','') not in ALPHABET or any(x not in DIGITS for x in m.group(2,3)):
        return text
    last = DIGITS.index(m[2])*10 + DIGITS.index(m[3])
    pair = ('oh '+m[3] if last<10 else SMALL[last] if last<20 else
            TENS[last//10]+(' '+m[3] if last%10 else ''))
    unit = 'Twelve '+m[1]+', nineteen '+pair
    reply = m[4]
    if reply.startswith('CAD status '):
        reply = STATUS_WORDS.get(reply[11:].rstrip('.'),'Status unavailable')+'.'
    else:
        reply = 'Central. '+reply
    return unit+'. '+reply

# Piper acknowledges each completed WAV by printing its path. Keep the
# model resident and reuse one anonymous memory file under a single lock.
import threading
import select
import atexit
_voice_lock=threading.Lock()
_worker=None
_buffer=None

@atexit.register
def stop_voice():
    global _worker,_buffer
    if _worker is not None:
        _worker.kill()
        _worker.wait()
        _worker.stdin.close()
        _worker.stdout.close()
        _worker=None
    if _buffer is not None:
        os.close(_buffer)
        _buffer=None

def synthesize(text):
    global _worker,_buffer
    with _voice_lock:
        try:
            if _worker is None or _worker.poll() is not None:
                stop_voice()
                _buffer=os.memfd_create('central-speech')
                path='/proc/self/fd/'+str(_buffer)
                _worker=subprocess.Popen(['/opt/las-voice/piper/piper','-m',
                    '/opt/las-voice/en_US-ljspeech-medium.onnx','--json-input',
                    '--length_scale','0.97','-q','-f',path],stdin=subprocess.PIPE,
                    stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,pass_fds=(_buffer,))
            path='/proc/self/fd/'+str(_buffer)
            job=json.dumps(dict(text=' '.join(text.split()),output_file=path))
            _worker.stdin.write((job+'\n').encode())
            _worker.stdin.flush()
            if not select.select([_worker.stdout],[],[],8)[0] or _worker.stdout.readline().strip()!=path.encode():
                raise ValueError('Voice worker failed')
            data=os.pread(_buffer,os.fstat(_buffer).st_size,0)
            os.ftruncate(_buffer,0)
            with wave.open(io.BytesIO(data)) as f:
                if (f.getframerate(),f.getsampwidth(),f.getnchannels())!=(22050,2,1):
                    raise ValueError('Invalid voice format')
                return f.readframes(f.getnframes())
        except Exception:
            stop_voice()
            raise

def pronunciation(text):
    return re.sub(r'\balpha\b','Al-fah',text,flags=re.I)

INTRO=('Twelve Alpha, nineteen oh one.', 'Twelve Alpha, nineteen oh two.')
FIXED=INTRO+('Central. Ten four.','Central. In service.','Central. Out of service.',
             'Central. En route.','Central. On scene.','Available.','On scene.',
             'Out of service.','En route.','Central. Status check logged.',
             'Go ahead. Full name, then eight digits. Month, day, year.',
             'Ten nine.', 'Central. Ten nine.')
_prepared={}

def prepare_voice():
    # Only synthesize fixed phrases here. Never cache personal or call data.
    from listen import recognize
    try:recognize([])
    except Exception:logging.warning('Speech warmup unavailable')
    for phrase in FIXED:
        if phrase not in _prepared:
            _prepared[phrase]=voice(phrase)
        time.sleep(.05)

def voice(text):
    """Render mono 16 kHz, 20 ms Opus frames locally."""
    import audioop
    text=radio_words(text)
    if text in _prepared:return _prepared[text]
    for intro in INTRO:
        if text.startswith(intro+' ') and intro in _prepared:
            return _prepared[intro]+voice(text[len(intro)+1:])
    text=pronunciation(text)
    try:
        raw=synthesize(text)
        if len(raw)<1000 or len(raw)%2:raise ValueError('Invalid speech output')
        pcm,_=audioop.ratecv(raw,2,1,22050,16000,None)
    except (OSError,subprocess.SubprocessError,ValueError,wave.Error,EOFError,AttributeError):
        logging.warning('Neural voice unavailable, using backup speech')
        wav = subprocess.run(['espeak-ng','-v','en-us+f3','-s','155','--stdout','--stdin'],
                             input=text.encode(),capture_output=True,check=True,timeout=8).stdout
        with wave.open(io.BytesIO(wav)) as f:
            if f.getsampwidth()!=2 or f.getnchannels()!=1:
                raise ValueError('unexpected audio format')
            pcm,_ = audioop.ratecv(f.readframes(f.getnframes()),2,1,f.getframerate(),16000,None)
    lib=ct.CDLL('libopus.so.0')
    lib.opus_encoder_create.restype=ct.c_void_p
    lib.opus_encoder_create.argtypes=[ct.c_int]*3+[ct.POINTER(ct.c_int)]
    lib.opus_encode.argtypes=[ct.c_void_p,ct.c_char_p,ct.c_int,ct.c_void_p,ct.c_int]
    lib.opus_encoder_destroy.argtypes=[ct.c_void_p]
    error=ct.c_int()
    enc=lib.opus_encoder_create(16000,1,2048,ct.byref(error))
    if not enc or error.value:
        raise RuntimeError('Opus encoder unavailable')
    try:
        result=[]
        buf=ct.create_string_buffer(1500)
        for off in range(0,len(pcm),640):
            n=lib.opus_encode(enc,pcm[off:off+640].ljust(640,b'\0'),320,buf,len(buf))
            if n<=0: raise ValueError('invalid Opus frame')
            result.append(buf.raw[:n])
        return result
    finally:
        lib.opus_encoder_destroy(enc)


def ogg_opus(packets):
    """Wrap original mono packets with Ogg checksums and 48 kHz granules."""
    opus=ct.CDLL('libopus.so.0')
    samples=opus.opus_packet_get_nb_samples
    samples.argtypes=[ct.c_char_p,ct.c_int,ct.c_int]
    serial=uuid.uuid4().int & 0xffffffff
    table=[]
    for i in range(256):
        x=i<<24
        for _ in range(8):
            x=((x<<1)^(0x04c11db7 if x&0x80000000 else 0))&0xffffffff
        table.append(x)
    out=bytearray()
    pos=0
    def page(data,seq,flag):
        segments=bytes([255]*(len(data)//255)+[len(data)%255])
        buf=bytearray(struct.pack('<4sBBQIIIB',b'OggS',0,flag,pos,serial,seq,0,len(segments))+segments+data)
        crc=0
        for byte in buf:
            crc=((crc<<8)&0xffffffff)^table[(crc>>24)^byte]
        struct.pack_into('<I',buf,22,crc)
        out.extend(buf)
    page(b'OpusHead'+struct.pack('<BBHIhB',1,1,0,16000,0,0),0,2)
    page(b'OpusTags'+struct.pack('<I',3)+b'LAS'+struct.pack('<I',0),1,0)
    for i,p in enumerate(packets):
        n=samples(p,len(p),48000)
        if n<=0:raise ValueError('Invalid Opus packet')
        pos+=n
        page(p,i+2,4 if i==len(packets)-1 else 0)
    return bytes(out)

def field_update(raw):
    body=' '.join(re.findall('[a-z0-9]+',raw.lower())).removeprefix('central ')
    if not body or re.search(r'\b(run|check|records?|plate|licen[sc]e|date of birth|birth date|born|d o b|dob|social security|warrants?|confirm|cancel|code four|code 4|code for|code fore|radio test|my status|my assignment|repeat|copy|all good|i am okay|i m okay|i am safe|i m safe|i m good|i am good|everything is okay|help me|not okay|can t breathe)\b',body):return False
    if re.search(r'\b(shots?|gunfire|weapons?|armed subject|officer down|need (?:immediate )?back ?up|send back ?up|requesting back ?up|making entry|on scene|all clear|correction|cleared|clear of|back in service)\b',body):return True
    if panic_code(raw) or status_intent(raw) or re.match(r'^(?:ten |10|show me|mark me|where|what|who|can you|dispatch a|affirmative|negative|yes|no$)',body):return False
    return command('central '+body,1) in (None,'unclear') and not dispatch_request('central '+body,1)

class Bridge:
    def __init__(self,env):
        self.env=env
        self.name=env['ZELLO_USERNAME']
        self.channel=env['ZELLO_CHANNEL']
        self.seq=0
        self.pending={}
        self.text_seen={}
        self.prompts={}
        self.confirmations={}
        self.status_pending={}
        self.welfare={}
        self.clarify={}
        self.conflicts=set()
        self.decoding=set()
        self.audio={}
        self.local_tasks=set()
        self.streams={}
        self.assignments={}
        self.captures={}
        self.sent={}
        self.panic_queue=asyncio.Queue()
        self.civil=set()
        self.online=asyncio.Event()
        self.output=asyncio.Lock()
        self.queue=asyncio.PriorityQueue(64)
        self.mode='off'
        self.last={}
    def cad(self,path,fields):
        req=urllib.request.Request('https://cad.lakesareasecurity.com/api/central/'+path,
            json.dumps(dict(fields,Channel=self.channel)).encode(),
            {'Content-Type':'application/json','Authorization':'Bearer '+self.env['LAS_CENTRAL_RADIO']})
        with urllib.request.urlopen(req,timeout=6) as res:
            return json.load(res)
    async def send(self,cmd,**data):
        self.seq+=1
        seq=self.seq
        f=self.pending[seq]=asyncio.get_running_loop().create_future()
        try:
            await self.ws.send(json.dumps(dict(data,command=cmd,seq=seq)))
            msg=await asyncio.wait_for(f,8)
            if msg.get('success')!=True:
                raise RuntimeError('Zello rejected '+cmd)
            return msg
        finally:
            self.pending.pop(seq,None)
    async def speak(self,to,text,direct=False,*,broadcast=False):
        if not to or not self.online.is_set(): raise RuntimeError('No private recipient')
        frames=await asyncio.to_thread(voice,text)
        async with self.output:
            header=base64.b64encode(struct.pack('<HBB',16000,1,20)).decode()
            target={'channel':self.channel} if broadcast else {'username':to} if direct else {'channel':self.channel,'for':to}
            reply=await self.send('start_stream',type='audio',
                codec='opus',codec_header=header,packet_duration=20,**target)
            sid=reply['stream_id']
            try:
                start=time.monotonic()
                for i,frame in enumerate(frames):
                    await self.ws.send(struct.pack('!BII',1,sid,0)+frame)
                    await asyncio.sleep(max(0,start+(i+1)*.02-time.monotonic()))
            finally:
                self.seq+=1
                await self.ws.send(json.dumps(dict(command='stop_stream',seq=self.seq,stream_id=sid,**({'username':to} if direct else {'channel':self.channel}))))
    def followup(self,sender,direct,words,confidence):
        key=(sender,direct)
        if self.mode=='live' and self.confirmations.get(key,0)>time.monotonic():
            phrase=' '.join(re.sub('[^a-z0-9 ]',' ',words.lower()).split()).removeprefix('central ')
            if phrase in ('cancel check','cancel','cancelled checked','canceled check','cancelled check','cancel checked'):return 'records-cancel',{}
            if phrase in ('confirm check','confirmed check','confirm'):
                return ('records-confirm',{}) if .80<=confidence<=1 else ('retry-confirm',{})
            if re.search(r'\b(confirm|confirmed|confirmation|check|checked)\b',phrase) and not phrase.startswith(('run ','check ','radio ','status ')):
                return 'retry-confirm',{}
        if status_intent(words) or words.lower().strip().endswith(('confirm status','cancel status')):return None
        if self.mode!='live' or self.prompts.get(key,0)<=time.monotonic():
            self.prompts.pop(key,None)
            return None
        text=' '.join(re.sub('[^a-z0-9 ]',' ',words.lower()).split())
        if text in ('cancel','cancel check','central cancel','central cancel check'):
            return 'records-cancel',{}
        if command(text,1) not in (None,'unclear') or dispatch_request(text,1):return None
        if re.match(r'^central (?:run |check )?(?:plate|vehicle|tag|north dakota|minnesota|nd |mn )',text):return None
        if confidence<.30:return 'retry-both',{}
        return person_followup(text)

    def panic(self,sender,direct,ts,code):
        if self.mode!='live' or not sender or code not in ('10-31','10-57'):return
        self.panic_queue.put_nowait((sender,direct,ts,code,uuid.uuid4().hex))

    async def emergencies(self):
        # A slow records lookup or long spoken response must not delay CAD.
        while True:
            sender,direct,ts,code,key=await self.panic_queue.get()
            try:
                if time.time()-ts>40:continue
                res=await asyncio.to_thread(self.cad,'radio',dict(ID=key,Direct=direct,Query={},Claimed='',Sender=sender,At=int(ts),Code=code,Place=''))
                reply=res['reply'] if res.get('live') else 'Emergency not confirmed. Use alternate emergency procedures.'
            except Exception:
                logging.error('Emergency submission unconfirmed')
                reply='Emergency not confirmed. Use alternate emergency procedures.'
            try:
                await self.speak(sender,reply,direct)
            except Exception:
                logging.error('Emergency receipt could not be delivered')

    def receive(self,m):
        cmd=m.get('command')
        if not cmd and m.get('seq') in self.pending:
            f=self.pending[m['seq']]
            if not f.done(): f.set_result(m)
            return
        if cmd=='on_text_message' and self.mode=='live':
            direct='channel' not in m
            if not direct and (m.get('channel')!=self.channel or m.get('for') not in (None,False,'',self.name)):return
            sender=m.get('username') if direct else m.get('from')
            mid=m.get('message_id')
            if not sender or sender==self.name or m.get('from',sender)!=sender or not isinstance(mid,int) or m.get('call_id') or m.get('history'):return
            key=(sender,direct,mid)
            if key in self.text_seen or self.queue.full():return
            text=m.get('text','').strip()
            urgent=panic_code(text) if len(text)<=200 else None
            if urgent:
                self.text_seen[key]=time.monotonic()
                self.panic(sender,direct,time.time(),urgent)
                return
            if sender in self.civil and text.lower().removeprefix('central ') in ('backup','request backup') and not self.queue.full():
                self.text_seen[key]=time.monotonic()
                self.queue.put_nowait((0,time.time(),uuid.uuid4().hex,direct,{},'',sender,'10-55',''))
                return
            req=self.followup(sender,direct,text,1) if text and len(text)<=200 else None
            if not text or len(text)>200 or (not req and not direct and not re.match(r'^central\b',text,re.I)):return
            req=req or record_request(text if text.lower().startswith('central') else 'central '+text,1)
            if not req:
                if not re.search(r'\b(run|check|plate|person|records)\b',text,re.I):return
                req=('records-help',{})
            self.text_seen[key]=time.monotonic()
            self.queue.put_nowait((1,time.time(),uuid.uuid4().hex,direct,req[1],'',sender,req[0],''))
            return
        sid=m.get('stream_id')
        if cmd=='on_channel_status' and m.get('channel')==self.channel:
            if m.get('status')=='online': self.online.set()
            else: self.online.clear()
        if cmd=='on_stream_start' and sid is not None:
            self.streams.pop(sid,None)
            self.audio.pop(sid,None)
            if (m.get('channel')==self.channel and m.get('from') and m['from']!=self.name
                and not m.get('message_id') and m.get('for') in (None,False,'',self.name)):
                self.streams[sid]=(m['from'],time.time(),False)
            elif ('channel' not in m and m.get('username') and m['username']!=self.name
                  and not m.get('message_id') and m.get('from',m['username'])==m['username']):
                self.streams[sid]=(m['username'],time.time(),True)
            if sid in self.streams and self.mode in ('shadow','live'):
                logging.info('Inbound audio stream')
                if (m.get('codec')=='opus' and (self.streams[sid][0] in self.assignments or self.streams[sid][0] in ('admin','dylan.sebesta') or self.streams[sid][0] in self.civil)
                        and len(self.audio)<4):
                    self.audio[sid]=[]
                    sender,ts,direct=self.streams[sid]
                    if not direct and not m.get("for") and self.assignments.get(sender) and sender not in self.civil:
                        self.captures[sid,ts]=self.assignments[sender]
        if cmd=='on_stream_stop' and sid in self.streams and self.mode in ('shadow','live'):
            sender,ts,direct=self.streams[sid]
            frames=self.audio.pop(sid,None)
            if frames and len(self.local_tasks)<4:
                self.decoding.add((sid,ts))
                task=asyncio.create_task(self.listen(sid,ts,frames))
                task.add_done_callback(lambda _,key=(sid,ts):self.decoding.discard(key))
                self.local_tasks.add(task)
                task.add_done_callback(self.local_tasks.discard)
            elif self.mode=='shadow' and direct and sender in ('admin','dylan.sebesta'):
                asyncio.get_running_loop().call_later(3,self.receipt,sid,ts)
            return
        if cmd!='on_transcription' or sid not in self.streams: return
        if self.mode=='shadow':logging.warning('Simulation: transcription received')
        sender,ts,direct=self.streams[sid]
        if self.mode=='shadow':
            logging.warning('Simulation: sender=%s partial=%s stale=%s confidence=%s',
                'exact' if m.get('sender')==sender else 'missing' if not m.get('sender') else
                'case' if str(m['sender']).casefold()==sender.casefold() else 'different',
                bool(m.get('truncated')),time.time()-ts>40,m.get('confidence') if isinstance(m.get('confidence'),(float,int)) else 'missing')
        if m.get('truncated') or time.time()-ts>40 or not 0<=float(m.get('confidence',0))<=1:return
        if self.mode=='shadow' and (sid in self.audio or (sid,ts) in self.decoding):return
        # A fixed radio test is addressed only to the original Zello stream
        # account. Never forward a mismatched transcript to CAD.
        check=False
        if self.mode=='shadow' and sender in ('admin','dylan.sebesta'):
            phrase=' '.join(re.sub('[^a-z0-9 ]',' ',m.get('text','').lower()).split())
            check=bool(re.fullmatch(r'(?:central )?(?:radio check|radio cheque|radio test)(?: central| over)?',phrase)) or phrase in ('central radio check','central ten two','central ten to','central ten too','central 10 02','central 10 2','central 102','central 1002')
            logging.warning('Simulation: fixed check phrase=%s',check)
            if sender!=m.get('sender') and not check:return
            if check and .55<=float(m.get('confidence',0))<=1 and (sender!=m.get('sender') or float(m['confidence'])<.88):
                self.streams.pop(sid)
                self.queue.put_nowait((1,ts,uuid.uuid4().hex,'check-only',{},'',sender,'10-02',''))
                return
        if m.get('sender')!=sender:
            self.conflicts.add((sid,ts))
            return
        if direct and self.mode=='shadow' and sender in ('admin','dylan.sebesta') and not check:return
        text=m.get('text','').strip()
        if self.mode=='live' and panic_code(text) and float(m.get('confidence',0))>=.75:
            self.streams.pop(sid,None)
            self.audio.pop(sid,None)
            self.panic(sender,direct,ts,panic_code(text))
            return
        if (sid,ts) in self.captures and (sid in self.audio or (sid,ts) in self.decoding):return
        if self.mode=='live' and (sid in self.audio or (sid,ts) in self.decoding):
            if command(text,float(m.get('confidence',0))) in (None,'unclear') or 'confirm status' in text.lower() or 'cancel status' in text.lower():
                return
        follow=self.followup(sender,direct,text,float(m.get('confidence',0)))
        if follow and follow[0].startswith('retry-') and (sid in self.audio or (sid,ts) in self.decoding):return
        self.streams.pop(sid)
        if follow and not self.queue.full():
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,follow[1],'',sender,follow[0],''))
            return
        match=re.fullmatch(r'(.+?)\s+at\s+(.+)',text,re.I)
        words,claimed=parse_identity(match[1] if match else text)
        code=command(words,float(m.get('confidence',0)))
        if self.mode=='shadow':
            logging.warning('Simulation: %s','radio check' if code=='10-02' else 'unrecognized' if code in (None,'unclear') else 'other command')
        if not code:return
        place=''
        if match:
            if code in ('10-88','10-91','10-92'):place=match[2][:180]
            elif code not in ('10-31','10-57'):code='unclear'
        query={}
        if not match and code=='unclear':
            req=record_request(words,float(m.get('confidence',0)))
            if req:
                code,query=req

        if code not in ('10-31','10-57'):
            action=dispatch_request(text,float(m.get('confidence',0)))
            if action:code,place=action
        if code=='unclear' and not claimed and self.mode=='live' and not match and sender in ('admin','dylan.sebesta'):
            guess=interpret(words) if float(m.get('confidence',0))>=.65 else None
            if guess and not guess.startswith(('ask-','status-')):code=guess
            elif guess:place=guess
        if direct and not code.startswith('desk-') and code not in ('10-31','10-57','10-02') and not code.startswith('records-'):return
        level=0 if code in ('10-31','10-57') else 1
        self.queue.put_nowait((level,ts,uuid.uuid4().hex,direct,query,claimed,sender,code,place))
    def audio_packet(self,packet):
        if not 9<len(packet)<=4010 or packet[0]!=1:return
        sid,seq=struct.unpack_from('!II',packet,1)
        if sid not in self.audio:return
        frames=self.audio[sid]
        if len(frames)>=(6000 if (sid,self.streams[sid][1]) in self.captures else 800) or (frames and seq!=frames[-1][0]+1):
            self.audio.pop(sid,None)
            return
        frames.append((seq,packet[9:]))


    async def capture_update(self,sid,ts,original,raw,score,packets,strain=False):
        sender,_,direct=original
        number=self.captures.get((sid,ts),'')
        if (not number or direct or self.mode!='live' or self.assignments.get(sender)!=number
                or sender in self.civil or self.streams.get(sid)!=original or time.time()-ts>145
                or self.confirmations.get((sender,direct),0)>time.monotonic()
                or self.prompts.get((sender,direct),0)>time.monotonic() or record_request(raw,1) or not field_update(raw)):
            return False
        try:
            clip=await asyncio.to_thread(ogg_opus,packets)
        except Exception:
            logging.warning('Radio clip unavailable')
            clip=b''
        try:
            result=await asyncio.to_thread(self.cad,'update',dict(Sender=sender,ID=uuid.uuid4().hex,
                Number=number,At=int(ts*1000),Transcript=raw,Confidence=score,Strain=strain,
                Audio=base64.b64encode(clip).decode() if len(clip)<3600000 else ''))
        except Exception:
            logging.error('CAD radio logging unavailable')
            return False
        if not result.get('logged'):return False
        if self.streams.get(sid)==original:self.streams.pop(sid,None)
        if not result.get('urgent') and not result.get('holdCopy'):
            try:await self.speak(sender,result['reply'])
            except Exception:logging.warning('Log acknowledgement unavailable')
        return True

    async def listen(self,sid,ts,frames):
        # A constrained transcript alone never authorizes a status change.
        record=None
        cues={}
        raw=''
        score=0
        original=self.streams.get(sid)
        try:
            from listen import recognize
            packets=[frame for _,frame in frames]
            if original and self.mode=='live':
                # Decode the authenticated audio stream itself, never an unrelated
                # transcript. A separate confirmation is required for each lookup.
                raw,score=await asyncio.to_thread(recognize,packets,None,cues)
                if (score>=.65 and dispatch_request(raw,1)==('desk-picture','') and self.streams.get(sid)==original
                        and (sid,ts) not in self.conflicts and not self.queue.full()):
                    self.streams.pop(sid,None)
                    self.queue.put_nowait((1,ts,uuid.uuid4().hex,original[2],{},'',original[0],'desk-picture',''))
                    return
                record=self.followup(original[0],original[2],raw,score)
                if (not record and self.confirmations.get((original[0],original[2]),0)>time.monotonic()
                        and (not raw or re.match(r'^(?:central )?(?:confer|confirm|cancel|check)',raw))):
                    record=('retry-confirm',{})
                if not record and (sid,ts) in self.captures and await self.capture_update(sid,ts,original,raw,score,packets,cues.get("strain",False)):return
                if original[2] and not raw.startswith('central ') and not status_intent(raw):raw='central '+raw
                if not record and raw.startswith('central ') and score>=.45:
                    draft=record_request(raw,1)
                    if draft and draft[0] in ('records-start','records-person','records-plate','records-help'):record=draft
                    elif draft and score>=.92 and raw in ('central confirm check','central confirmed check','central cancel check','central cancel'):
                        record=draft
                if not record and re.match(r'^central (?:run|check|confirm check|cancel check|records|ten twenty eight)',raw):
                    record=('records-person' if 'person' in raw else 'records-help',{})
            words,confidence=await asyncio.to_thread(recognize,packets,PREVIEW_GRAMMAR) if not record or panic_code(raw) else ('',0)
        except Exception as exc:
            logging.warning('Local recognition unavailable (%s)',type(exc).__name__)
            words,confidence='',0
        stream=self.streams.get(sid)
        if self.mode not in ('shadow','live') or not stream or stream[1]!=ts or time.time()-ts>40:return
        sender,_,direct=stream
        if self.mode=='live' and panic_code(raw) and (sid,ts) not in self.conflicts and (score>=.70 or (raw=='central may day' and score>=.60 and confidence>=.95)) and confidence>=.75 and panic_code(raw)==panic_code(words):
            self.streams.pop(sid,None)
            self.panic(sender,direct,ts,panic_code(raw))
            return
        if self.mode=='live' and sender in self.civil and raw.removeprefix('central ') in ('backup','request backup','requesting backup','i need backup','send backup') and score>=.8 and (sid,ts) not in self.conflicts and not self.queue.full():
            self.streams.pop(sid,None)
            self.queue.put_nowait((0,ts,uuid.uuid4().hex,direct,{},'',sender,'10-55',''))
            return
        if record and self.mode=='live' and not self.queue.full():
            self.streams.pop(sid,None)
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,record[1],'',sender,record[0],''))
            return
        if self.mode=='live' and (re.search(r'\b(?:help me|i need help|i m scared|not okay|i am scared|can t breathe)\b',raw) or (cues.get('strain') and raw.startswith('central ') and not status_intent(raw) and not any(x in raw for x in ('emergency','officer down','backup','ten ')))) and not self.queue.full():
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,'welfare-query',''))
        if self.mode=='live' and self.local_status(sender,direct,raw,score,words,confidence,ts,(sid,ts) in self.conflicts):
            self.streams.pop(sid,None)
            return
        if self.mode=='live' and raw and not self.queue.full():
            clear,claim=parse_identity(raw)
            context=self.clarify.get((sender,direct))
            addressed=clear.startswith('central ') or direct
            if context and 0<=ts-context[1]<25:
                addressed=True
                if context[0]=='ask-record':clear='central check '+clear.removeprefix('central ')
            if addressed and not claim and not self.confirmations.get((sender,direct),0)>time.monotonic():
                guess=interpret(clear) if score>=.28 else None
                if guess and (guess.startswith(('ask-','status-')) or score>=.40):
                    self.streams.pop(sid,None)
                    self.clarify.pop((sender,direct),None)
                    self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,guess,''))
                    return
        phrase,claimed=parse_identity(words)
        code=command(phrase,confidence)
        action=dispatch_request(phrase,1) if confidence>=.60 and '[unk]' not in phrase else None
        if phrase.startswith('central ') and '[unk]' not in phrase and confidence>=.50:
            code=command(phrase,1)
            if phrase in ('central correct time','central what time is it'):code='10-36'
        if action and action[0]=='desk-assignment' and self.mode=='live' and 'assignment' not in raw.split():
            action=None
        if phrase.startswith(('central run ','central confirm check')):code='records-preview'
        if action and not claimed and action[0] in ('desk-status','desk-assignment') and not self.queue.full():
            self.streams.pop(sid,None)
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,action[0],''))
            return
        if phrase=='radio check' and confidence>=.55:code='10-02'
        if code=='unclear' and confidence>=.6:
            if phrase=='central ten for':code='10-04'
            elif phrase=='central on scene':code='10-97'
        if code=='unclear' and confidence>=.55 and command(phrase,1)=='10-02':code='10-02'
        if self.mode=='shadow' and not claimed and code=='10-02' and confidence>=.88 and '[unk]' not in phrase and phrase.startswith('central ') and not self.queue.full():
            self.streams.pop(sid,None)
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,code,''))
            return
        if self.mode=='live':
            self.streams.pop(sid,None)
            if self.queue.full() or not (direct or 'central' in phrase.split() or raw.startswith('central ')):return
            if code=='records-preview' and ('run' in raw.split() or 'check' in raw.split()):
                self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,'records-person' if 'person' in phrase else 'records-help',''))
            elif not claimed and code in ('10-02','10-36') and confidence>=.60:
                self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,code,''))
            else:
                self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,'unclear',''))
            return
        if claimed or code in (None,'unclear') or self.queue.full():
            logging.warning('Simulation: local command unverified')
            if direct or 'central' in phrase.split():
                self.streams.pop(sid,None)
                if not self.queue.full():self.queue.put_nowait((1,ts,uuid.uuid4().hex,'check-only',{},'',sender,'audio-only',''))
            return
        logging.warning('Simulation: local command recognized')
        self.streams.pop(sid,None)
        self.queue.put_nowait((1,ts,uuid.uuid4().hex,'check-only',{},'',sender,code,''))

    def local_status(self,sender,direct,raw,score,words,confidence,ts,conflict):
        key=(sender,direct)
        pending=self.status_pending.get(key)
        body=raw.removeprefix('central ')
        if body in ('code four','code 4','code for','code fore') and 0<=ts-self.welfare.get(key,0)<90:
            if conflict or self.queue.full():return False
            verified=(score>=.85 and body in ('code four','code 4')) or (score>=.80 and words.removeprefix('central ')=='code four' and confidence>=.95)
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,'10-99' if verified else 'status-offer-10-99',''))
            return True
        if pending and not conflict and not self.confirmations.get(key,0)>time.monotonic() and 0<=ts-pending[1]<=30 and score>=.88:
            if body in ('yes please','affirmative','that s correct','yes that s right'):
                self.status_pending.pop(key,None)
                if not self.queue.full():self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,pending[0],''))
                return True
            elif body in ('no','negative','never mind','cancel'):body='cancel status'
        if body in ('confirm status','confirmed status','cancel status','cancelled status'):
            if not pending or ts<pending[1] or ts-pending[1]>30:return False
            if 'cancel' in body:
                self.status_pending.pop(key,None)
                code='status-cancelled'
            elif words.removeprefix('central ')=='confirm status' and ((score>=.50 and confidence>=.92) or (score>=.85 and confidence>=.80)):
                self.status_pending.pop(key,None)
                code=pending[0]
            else:code='status-retry'
        else:
            clear,claim=parse_identity(raw)
            candidate=status_intent(clear)
            if 0<=ts-self.welfare.get(key,0)<90 and body in ('i am okay','i m okay','i am good','i m good','all good','everything is okay','i am safe','i m safe'):
                candidate='10-99'
                conflict=True
            if not candidate and re.fullmatch(r'(?:central )?(?:(?:show|mark|put) me and service|ten eat)',clear) and status_intent(words)=='10-08':
                candidate='10-08'
                conflict=True
            if not candidate or claim or score<.25:return False
            if self.confirmations.get(key,0)>time.monotonic() and not raw.startswith('central '):return False
            agreed=status_intent(words)==candidate and confidence>=.65
            addressed=raw.startswith('central ') or raw.endswith(' central')
            self.status_pending.pop(key,None)
            if addressed and agreed and score>=.88 and not conflict:
                code=candidate
            else:
                code='status-offer-'+candidate
        if not self.queue.full():
            self.queue.put_nowait((1,ts,uuid.uuid4().hex,direct,{},'',sender,code,''))
        return True

    def receipt(self,sid,ts):
        stream=self.streams.get(sid)
        if not stream or stream[1]!=ts or not stream[2] or self.mode!='shadow':return
        sender=self.streams.pop(sid)[0]
        if time.time()-ts>40 or self.queue.full():return
        logging.warning('Simulation: direct voice without verified transcript')
        self.queue.put_nowait((1,ts,uuid.uuid4().hex,'check-only',{},'',sender,'audio-only',''))
    async def rx(self):
        async for packet in self.ws:
            if isinstance(packet,str):
                self.receive(json.loads(packet))
            elif self.mode in ('shadow','live'):self.audio_packet(packet)
        raise ConnectionError('Zello disconnected')
    async def radio(self):
        while True:
            _,ts,key,direct,query,claimed,sender,code,place=await self.queue.get()
            if time.time()-ts>40:continue
            try:
                if direct=='check-only':
                    if self.mode=='shadow' and (await asyncio.to_thread(self.cad,'poll',{}))['mode']=='shadow':
                        reply='Central. Simulation only. Audio received. Command not verified.'
                        if code=='records-preview':reply='Central. Simulation only. Records search unavailable. Use your terminal.'
                        elif code=='10-36':
                            from datetime import datetime
                            from zoneinfo import ZoneInfo
                            reply='Central. '+datetime.now(ZoneInfo('America/Chicago')).strftime('%H %M')+' Central time. Simulation only.'
                        elif code=='10-02':reply='Central. Ten four. Simulation only.'
                        elif code.startswith('10-') and code in SPOKEN.values():
                            reply='Central. Simulation only. Heard ten '+ ' '.join(DIGITS[int(x)] for x in code[3:])+'. No action taken.'
                        await self.speak(sender,reply,True)
                        logging.warning('Simulation: private test sent to stream origin')
                    continue
                prompt=(sender,direct)
                if code in QUESTIONS or (code=='unclear' and not claimed and self.mode=='live' and sender in ('admin','dylan.sebesta')):
                    if self.mode!='live':continue
                    kind=code if code in QUESTIONS else place if place in QUESTIONS else 'ask-repeat'
                    await self.speak(sender,QUESTIONS[kind],direct)
                    if kind!='ask-repeat':self.clarify[prompt]=(kind,time.time())
                    continue
                if code=='welfare-query':
                    await self.speak(sender,'Central. I hear you. Are you safe? Do you need immediate help?',direct)
                    continue
                if code.startswith('status-'):
                    if self.mode!='live':continue
                    if code.startswith('status-offer-'):
                        candidate=code.removeprefix('status-offer-')
                        await self.speak(sender,'Show you '+STATUS_ACTIONS[candidate]+'? Say confirm status or cancel status.',direct)
                        self.status_pending[prompt]=(candidate,time.time())
                    elif code=='status-cancelled':await self.speak(sender,'Status unchanged.',direct)
                    else:await self.speak(sender,'Ten nine. Confirm or cancel that status?',direct)
                    continue
                if code in STATUS_ACTIONS:self.status_pending.pop(prompt,None)

                if code=='retry-confirm':
                    if self.mode=='live' and self.confirmations.get(prompt,0)>time.monotonic():
                        await self.speak(sender,'Check pending. Say confirm check, or cancel check.',direct)
                    continue
                if code.startswith('retry-'):
                    if self.mode=='live' and self.prompts.get(prompt,0)>time.monotonic():
                        reason={'retry-name':'I missed the name.','retry-date':'I missed the birth date.','retry-both':'I could not verify the details.'}[code]
                        await self.speak(sender,'Ten nine. '+reason+' Full name and birth date, month, day, year.',direct)
                    continue
                if code.startswith('records-'):
                    self.prompts.pop(prompt,None)
                    self.confirmations.pop(prompt,None)
                res=await asyncio.to_thread(self.cad,'radio',dict(ID=key,Direct=direct,Query=query,Claimed=claimed,Sender=sender,At=int(ts),Code=code,Place=place))
                if code=='10-99' and res.get('live'):self.welfare.pop(prompt,None)
                text=res['reply'].replace('Say again. No action taken.','Ten nine.').replace('Say again using a single ten code.','Ten nine.')
                if code.startswith('records-') and res.get('pendingCheck') and self.mode=='live' and res.get('live') is True:
                    self.confirmations[prompt]=time.monotonic()+60
                if code=='records-person' and self.mode=='live' and res.get('live') is True and 'eight digits' in text:
                    await self.speak(sender,'Go ahead. Full name, then eight digits. Month, day, year.',direct)
                    self.prompts[prompt]=time.monotonic()+45
                    continue
                if code.startswith('desk-'):
                    if res.get('briefing') is True or self.mode=='live' and res.get('live') is True:
                        await self.speak(sender,text,direct)
                    continue
                if (self.mode=='shadow' and res.get('live') is False and code=='10-02'
                        and text=='Simulation only. Receiving Well'):
                    await self.speak(sender,'Central. Ten four. Simulation only.',direct)
                    logging.warning('Simulation: private radio check transmitted')
                    continue
                if (self.mode=='shadow' and res.get('live') is False and
                        text.startswith('Simulation only. ') and code in SPOKEN.values()):
                    await self.speak(sender,'Central. Simulation only. '+text.removeprefix('Simulation only. ')+'. No action taken.',direct)
                    continue
                if code=='10-09' and res.get('live') is True and not claimed:
                    text=self.last[sender][1] if sender in self.last and time.monotonic()-self.last[sender][0]<60 else 'Which transmission do you need?'
                if self.mode=='live' and res.get('live') is True:
                    await self.speak(sender,text,direct)
                    if code.startswith('records-'):continue
                    if code!='10-09':self.last[sender]=(time.monotonic(),text)
            except Exception as exc:
                logging.warning('Radio command unavailable (%s)',type(exc).__name__)
    async def dispatch(self):
        delivered=''
        while True:
            await self.online.wait()
            now=time.monotonic()
            self.streams={k:v for k,v in self.streams.items() if time.time()-v[1]<(150 if (k,v[1]) in self.captures else 50)}
            self.captures={k:n for k,n in self.captures.items() if k[0] in self.streams and self.streams[k[0]][1]==k[1]}
            self.conflicts={(sid,ts) for sid,ts in self.conflicts if sid in self.streams and self.streams[sid][1]==ts}
            self.audio={k:v for k,v in self.audio.items() if k in self.streams and self.mode in ("shadow","live")}
            self.text_seen={k:v for k,v in self.text_seen.items() if now-v<600}
            self.sent={k:v for k,v in self.sent.items() if now-v<240}
            try:
                result=await asyncio.to_thread(self.cad,'poll',{'Delivered':delivered} if delivered else {})
                delivered=''
                if self.mode!=result['mode']:
                    self.streams.clear()
                    self.audio.clear()
                    self.last.clear()
                    self.prompts.clear()
                    self.confirmations.clear()
                    self.status_pending.clear()
                    self.welfare.clear()
                    self.clarify.clear()
                    while not self.queue.empty():self.queue.get_nowait()
                self.mode=result['mode']
                self.assignments=result.get('assignments',{})
                self.civil=set(result.get('civil',[]))
                for row in result['messages']:
                    if self.mode!='live' or row['id'] in self.sent:continue
                    broadcast=row['id'].startswith(('priority-one-welfare-','priority-one-distress-')) and row['to']=='channel'
                    try:
                        if broadcast:await self.speak(row['to'],row['text'],broadcast=True)
                        else:await self.speak(row['to'],row['text'])
                    except Exception:
                        logging.warning('Directed notification unavailable')
                        continue
                    if not broadcast:self.last[row['to']]=(time.monotonic(),row['text'])
                    if row['id'].startswith('welfare-'):
                        delivered=row['id']
                        self.welfare[(row['to'],False)]=time.time()
                    self.sent[row['id']]=time.monotonic()
                    break
            except Exception as exc:
                self.mode='off'
                logging.warning('Dispatch unavailable (%s)',type(exc).__name__)
            await asyncio.sleep(2)
    async def login(self):
        await self.send('logon',username=self.name,password=self.env['ZELLO_PASSWORD'],
                        channels=[self.channel],features={'transcriptions':True,'direct_messages':True})
        await asyncio.wait_for(self.online.wait(),20)
        logging.warning('Central connected to configured dispatch channel')
        await self.dispatch()
    async def run(self):
        import websockets
        network=self.env['ZELLO_NETWORK']
        if not re.fullmatch('[A-Za-z0-9-]+',network):raise ValueError('invalid network')
        async with websockets.connect('wss://zellowork.io/ws/'+network,ping_interval=12,ping_timeout=10) as self.ws:
            async with asyncio.TaskGroup() as tg:
                tg.create_task(asyncio.to_thread(prepare_voice))
                tg.create_task(self.rx())
                tg.create_task(self.login())
                tg.create_task(self.radio())
                tg.create_task(self.emergencies())

if __name__=='__main__':
    asyncio.run(Bridge(os.environ).run())
