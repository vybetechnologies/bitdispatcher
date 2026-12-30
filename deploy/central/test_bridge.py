import asyncio
import base64
import json
import os
import struct
import unittest
from unittest.mock import patch
from bridge import Bridge, command, voice, parse_identity

class TestCentral(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.b=Bridge({'ZELLO_USERNAME':'central','ZELLO_CHANNEL':'Test'})
    async def test_panic_paths(self):
        from bridge import panic_code
        from unittest.mock import AsyncMock,Mock
        import time
        b=self.b
        b.mode='live'
        for phrase in ('Central test panic','Central cancel panic','no emergency','panic drill','false alarm','Central emergency test'):
            self.assertIsNone(panic_code(phrase))
        b.cad=Mock(return_value={'live':True,'reply':'Emergency recorded in CAD.'})
        b.speak=AsyncMock()
        event=dict(command='on_text_message',channel='Test',message_id=101,text='PANIC',**{'from':'admin'})
        b.receive(dict(event,history=True))
        b.receive(dict(event,channel='Elsewhere'))
        self.assertTrue(b.panic_queue.empty())
        b.receive(event)
        b.receive(event)
        self.assertEqual(b.panic_queue.qsize(),1)
        task=asyncio.create_task(b.emergencies())
        try:
            async with asyncio.timeout(2):
                while not b.speak.await_count:await asyncio.sleep(.01)
            self.assertEqual(b.cad.call_args.args[1]['Code'],'10-57')
            self.assertEqual(b.cad.call_args.args[1]['Sender'],'admin')
        finally:
            task.cancel()
            await asyncio.gather(task,return_exceptions=True)
        ts=time.time()
        b.streams[11]=('admin',ts,False)
        with patch('listen.recognize',return_value=('central panic',.96)):
            await b.listen(11,ts,[(1,b'frame')])
        self.assertEqual(b.panic_queue.get_nowait()[3],'10-57')
        b.streams[13]=('admin',ts,False)
        with patch('listen.recognize',side_effect=[('central may day',.63),('central mayday',1)]):
            await b.listen(13,ts,[(1,b'frame')])
        self.assertEqual(b.panic_queue.get_nowait()[3],'10-57')
        b.streams[12]=('admin',ts,False)
        b.receive(dict(command='on_transcription',stream_id=12,sender='admin',text='Central, officer down',confidence=.95))
        self.assertEqual(b.panic_queue.get_nowait()[3],'10-31')
    def test_civil_mapping(self):
        b=self.b
        b.mode='live'
        b.civil={'server1'}
        start=dict(command='on_stream_start',channel='Test',codec='opus',stream_id=43,**{'from':'server1'})
        b.receive(start)
        self.assertIn(43,b.audio)
        b.receive(dict(start,stream_id=44,**{'from':'unmapped'}))
        self.assertNotIn(44,b.audio)
        b.receive(dict(command='on_text_message',channel='Test',text='Central backup',message_id=105,**{'from':'server1'}))
        self.assertEqual(b.queue.get_nowait()[-2],'10-55')

    def test_records(self):
        from bridge import record_request
        self.assertEqual(record_request('Central run North Dakota plate Alpha Bravo one two',.99)[1]['plate'],'AB12')
        self.assertEqual(record_request('Central run person Jane Doe DOB 1980-2-3',.99)[1]['dob'],'1980-02-03')
        self.assertIsNone(record_request('Central confirm',.61))
        for direct in (False,True):
            start={'username':'officer'} if direct else {'channel':'Test','from':'officer'}
            self.b.receive(dict(start,command='on_stream_start',stream_id=5))
            self.b.receive(dict(command='on_transcription',stream_id=5,text='Central run ND plate Alpha Bravo one two',sender='officer',confidence=.99))
            row=self.b.queue.get_nowait()
            self.assertEqual(row[3],direct)
            self.assertEqual(row[4]["plate"],"AB12")
    async def test_direct_records(self):
        from bridge import record_request
        b=self.b
        b.mode='live'
        request='central run person jane doe date of birth zero two zero three one nine eight zero'
        self.assertEqual(record_request(request,1)[1]['dob'],'1980-02-03')
        self.assertIsNone(record_request('central run person jane doe dob 02/30/1980',1))
        for i,(spoken,score,expect) in enumerate([(request,.63,'records-start'),('central confirm check',.70,'records-help'),('central confirm check',.99,'records-confirm'),('central confirmed check',1,'records-confirm')]):
            b.receive(dict(command='on_stream_start',username='admin',stream_id=i,codec='opus'))
            b.audio_packet(struct.pack('!BII',1,i,1)+b'frame')
            with patch('listen.recognize',return_value=(spoken,score)):
                b.receive(dict(command='on_stream_stop',stream_id=i))
                await asyncio.gather(*b.local_tasks)
            item=b.queue.get_nowait()
            self.assertEqual((item[3],item[-3],item[-2]),(True,'admin',expect))
        msg=dict(command='on_text_message',username='admin',message_id=22,text='run plate ND ABC123')
        b.receive(dict(msg,channel='Test'))
        b.receive(dict(msg,**{'from':'other'}))
        self.assertTrue(b.queue.empty())
        b.receive(msg);b.receive(msg)
        self.assertEqual(b.queue.get_nowait()[4]['plate'],'ABC123')
        self.assertTrue(b.queue.empty())

    async def test_dispatch_channel_records(self):
        b=self.b
        b.mode='live'
        for i,(phrase,code) in enumerate([
            ('central run person','records-person'),
            ('central person jane doe date of birth zero two zero three one nine eight zero','records-start'),
            ('central confirm check','records-confirm'),
            ('central run north dakota plate alpha bravo one two','records-start'),
            ('central cancel check','records-cancel'),
        ]):
            b.receive(dict(command='on_stream_start',channel='Test',stream_id=i,codec='opus',**{'from':'admin','for':False}))
            b.audio_packet(struct.pack('!BII',1,i,1)+b'frame')
            with patch('listen.recognize',return_value=(phrase,.99)):
                b.receive(dict(command='on_stream_stop',stream_id=i))
                await asyncio.gather(*b.local_tasks)
            row=b.queue.get_nowait()
            self.assertEqual((row[3],row[-3],row[-2]),(False,'admin',code))
            if i==1:self.assertEqual(row[4],dict(kind='person',name='jane doe',dob='1980-02-03'))
        msg=dict(command='on_text_message',channel='Test',message_id=44,text='Central run person Jane Doe DOB 1980-02-03',**{'from':'admin'})
        b.receive(dict(msg,channel='Everyone'))
        b.receive(dict(msg,**{'for':'other'}))
        b.receive(dict(msg,text='run person Jane Doe DOB 1980-02-03'))
        self.assertTrue(b.queue.empty())
        b.receive(msg)
        row=b.queue.get_nowait()
        self.assertFalse(row[3])
        self.assertEqual(row[4]['dob'],'1980-02-03')

    async def test_person_followup(self):
        from unittest.mock import AsyncMock
        from bridge import person_followup
        import time
        for date in ('zero two zero three one nine eight zero','02/03/1980','february third nineteen eighty','february 3rd 1980'):
            self.assertEqual(person_followup('Jane Doe '+date),('records-start',dict(kind='person',name='jane doe',dob='1980-02-03')))
        self.assertEqual(person_followup('Jane Doe February thirtieth nineteen eighty')[0],'retry-date')
        self.assertEqual(person_followup('02 03 1980')[0],'retry-name')
        b=self.b
        b.mode='live'
        b.speak=AsyncMock()
        requests=[]
        def cad(path,data):
            requests.append(data)
            return dict(live=True,reply='Central. Say Central, person, full name, date of birth, then eight digits. Month, day, year.' if data['Code']=='records-person' else 'Confirm check.')
        b.cad=cad
        async def send(i,words):
            b.receive(dict(command='on_stream_start',channel='Test',stream_id=i,codec='opus',**{'from':'admin'}))
            b.audio_packet(struct.pack('!BII',1,i,1)+b'frame')
            with patch('listen.recognize',return_value=(words,.92)):
                b.receive(dict(command='on_stream_stop',stream_id=i))
                await asyncio.gather(*b.local_tasks)
            async with asyncio.timeout(2):
                while b.speak.await_count<i:await asyncio.sleep(.01)
        task=asyncio.create_task(b.radio())
        try:
            await send(1,'central run person')
            self.assertIsNone(b.followup('dylan.sebesta',False,'Jane Doe 02031980',1))
            self.assertIsNone(b.followup('admin',True,'Jane Doe 02031980',1))
            self.assertIsNone(b.followup('admin',False,'central officer down',1))
            await send(2,'jane doe')
            self.assertEqual(len(requests),1)
            await send(3,'jane doe zero two zero three one nine eight zero')
            self.assertEqual(requests[-1]['Query'],dict(kind='person',name='jane doe',dob='1980-02-03'))
            self.assertEqual(requests[-1]['Code'],'records-start')
            self.assertFalse(requests[-1]['Direct'])
            self.assertNotIn(('admin',False),b.prompts)
            b.prompts['admin',False]=time.monotonic()-1
            self.assertIsNone(b.followup('admin',False,'Jane Doe 02031980',1))
        finally:
            task.cancel()
            await asyncio.gather(task,return_exceptions=True)

    async def test_pending_confirmation(self):
        import time
        b=self.b
        b.mode='live'
        b.confirmations['admin',False]=time.monotonic()+60
        self.assertIsNone(b.followup('other',False,'confirm check',1))
        self.assertIsNone(b.followup('admin',True,'confirm check',1))
        self.assertEqual(b.followup('admin',False,'confirm check',.4)[0],'retry-confirm')
        self.assertEqual(b.followup('admin',False,'cancel check',1)[0],'records-cancel')
        b.receive(dict(command='on_stream_start',channel='Test',stream_id=101,codec='opus',**{'from':'admin'}))
        b.audio_packet(struct.pack('!BII',1,101,1)+b'frame')
        with patch('listen.recognize',return_value=('confirmed check',.98)):
            b.receive(dict(command='on_stream_stop',stream_id=101))
            await asyncio.gather(*b.local_tasks)
        self.assertEqual(b.queue.get_nowait()[-2],'records-confirm')
        b.receive(dict(command='on_text_message',channel='Test',message_id=42,text='confirm check',**{'from':'admin'}))
        self.assertEqual(b.queue.get_nowait()[-2],'records-confirm')
        b.confirmations['admin',False]=time.monotonic()-1
        self.assertIsNone(b.followup('admin',False,'confirm check',1))
    def test_dispatch(self):
        from bridge import dispatch_request
        self.assertEqual(dispatch_request('Central, my status.',.98),('desk-status',''))
        self.assertEqual(dispatch_request('Central add note gate secure',.97),('desk-note','gate secure'))
        self.assertIsNone(dispatch_request('Central confirm update',.70))
        self.assertIsNone(dispatch_request('Central close routine call now',.99))
    def test_conversational(self):
        from bridge import interpret,QUESTIONS
        for phrase,code in [('what do you have me showing right now','desk-status'),
                            ('can you remind me where i am headed','desk-assignment'),
                            ('mind looking up a plate for me','records-plate'),
                            ('could you check someone for me','records-person'),
                            ('i just pulled up to the property','status-offer-10-97'),
                            ('finished here and ready for another call','status-offer-10-08'),
                            ('would you repeat that last part','10-09'),
                            ('ten nine','10-09'),('run a check','ask-record'),
                            ('i am not on scene',None),('he is available',None)]:
            self.assertEqual(interpret('central '+phrase),code,phrase)
        self.assertEqual(QUESTIONS['ask-repeat'],'Ten nine.')

    def test_unit_voice(self):
        from bridge import radio_words, pronunciation
        self.assertEqual(pronunciation('Twelve Alpha, nineteen oh one.'),'Twelve Al-fah, nineteen oh one.')
        self.assertEqual(pronunciation('alphabet alpha'),'alphabet Al-fah')
        self.assertEqual(radio_words('one two Alpha one nine zero one, Central. CAD status onscene.'),'Twelve Alpha, nineteen oh one. On scene.')
        self.assertEqual(radio_words('one two Alpha one nine zero two, Central. CAD status oos.'),'Twelve Alpha, nineteen oh two. Out of service.')
        self.assertEqual(radio_words('Plate one two Alpha one nine zero one.'),'Plate one two Alpha one nine zero one.')
        self.assertEqual(parse_identity('Twelve Alpha nineteen oh one Central ten four'),('central ten four','12-A-1901'))
        self.assertEqual(parse_identity('Central 12 Alpha 19 02 ten four'),('central ten four','12-A-1902'))
    async def test_status_commands(self):
        from unittest.mock import AsyncMock
        import time
        from bridge import status_intent
        for words in ('show me in service','Central, 10-8','Central show me 10-8','Central put me in service','Central ten eight','10-8'):
            self.assertEqual(status_intent(words),'10-08')
        for words in ('central not in service','do not show me in service','central ten eight ten seven','central show me in service tomorrow'):
            self.assertIsNone(status_intent(words))
        b=self.b
        b.mode='live'
        b.speak=AsyncMock()
        calls=[]
        def cad(path,payload):
            calls.append(payload)
            return dict(live=True,reply='In service.')
        b.cad=cad
        task=asyncio.create_task(b.radio())
        def heard(words,sender='admin',direct=False,conflict=False):
            return b.local_status(sender,direct,words,1,words,1,time.time(),conflict)
        try:
            self.assertFalse(heard('i am okay'))
            b.welfare[('admin',False)]=time.time()
            self.assertFalse(heard('i am not okay'))
            self.assertTrue(heard('i am okay'))
            async with asyncio.timeout(2):
                while not b.status_pending:await asyncio.sleep(.01)
            self.assertEqual(b.status_pending[('admin',False)][0],'10-99')
            self.assertTrue(heard('cancel status'))
            self.assertTrue(heard('ten eight'))
            async with asyncio.timeout(2):
                while not b.status_pending:await asyncio.sleep(.01)
            self.assertFalse(calls)
            self.assertFalse(heard('confirm status','other'))
            self.assertFalse(heard('confirm status',direct=True))
            self.assertTrue(heard('confirm status'))
            self.assertFalse(heard('confirm status'))
            async with asyncio.timeout(2):
                while not calls:await asyncio.sleep(.01)
            self.assertEqual(calls[0]['Code'],'10-08')
            self.assertTrue(heard('central on scene',conflict=True))
            async with asyncio.timeout(2):
                while not b.status_pending:await asyncio.sleep(.01)
            self.assertTrue(heard('cancel status'))
            self.assertFalse(heard('confirm status'))
            self.assertEqual(len(calls),1)
            self.assertTrue(heard('central show me in service'))
            async with asyncio.timeout(2):
                while len(calls)<2:await asyncio.sleep(.01)
            self.assertEqual(calls[1]['Code'],'10-08')
        finally:
            task.cancel()
            await asyncio.gather(task,return_exceptions=True)

    def test_codes(self):
        for phrase,expect in [('Central, ten four','10-04'),('Central ten seventy seven','10-77'),
            ('Central, 10-91','10-91'),('Central, ten ninety two','10-92'),
            ('Central 10-08','10-08'),('Central 10-1000','10-1000'),
            ('Central ten thirty one','10-31'),('Central on scene','10-97'),
            ('Central not on scene','unclear'),('Central, 10-07 10-08','unclear'),
            ('unrelated talk about Central',None)]:
            self.assertEqual(command(phrase,0.99),expect)
        self.assertEqual(command('Central 10-98',0.6),'unclear')
    def test_alphabet(self):
        for text in ('Central, 12 Alpha 1901, ten four', 'one two alpha one nine zero one Central ten four'):
            self.assertEqual(parse_identity(text),('central ten four','12-A-1901'))
    def test_authentication(self):
        b=self.b
        start={'command':'on_stream_start','stream_id':1,'channel':'Test','from':'officer'}
        tx={'command':'on_transcription','stream_id':1,'text':'Central 10-92 at Test Street','sender':'officer','confidence':0.98}
        for change in [{'sender':'fake'},{'truncated':True}]:
            b.receive(start);b.receive({**tx,**change});self.assertTrue(b.queue.empty())
        b.receive({**start,'channel':'Other'});b.receive(tx);self.assertTrue(b.queue.empty())
        b.receive(start);b.receive(tx);b.receive(tx)
        self.assertEqual(b.queue.qsize(),1)
        self.assertEqual(b.queue.get_nowait()[-3:],('officer','10-92','Test Street'))
    def test_partial_transcription(self):
        b=self.b
        b.mode='shadow'
        b.receive(dict(command='on_stream_start',channel='Test',stream_id=1,**{'from':'officer'}))
        tx=dict(command='on_transcription',stream_id=1,text='Central radio check',confidence=.98)
        b.receive(dict(tx,sender='officer',truncated=True))
        b.receive(dict(tx,sender='other'))
        self.assertTrue(b.queue.empty())
        b.receive(dict(tx,sender='officer'))
        self.assertEqual(b.queue.get_nowait()[-2],'10-02')
    def test_fixed_check(self):
        b=self.b
        b.mode='shadow'
        b.receive(dict(command='on_stream_start',channel='Test',stream_id=1,**{'from':'admin'}))
        tx=dict(command='on_transcription',sender='other',stream_id=1,text='Central radio check',confidence=.81)
        b.receive(dict(tx,text='Central on scene'))
        self.assertTrue(b.queue.empty())
        b.receive(tx)
        item=b.queue.get_nowait()
        self.assertEqual((item[3],item[-3]),('check-only','admin'))
    async def test_missing_transcript(self):
        b=self.b
        for mode,user in [('live','admin'),('shadow','unknown'),('shadow','admin')]:
            b.mode=mode
            b.receive(dict(command='on_stream_start',username=user,stream_id=2))
            with patch.object(asyncio.get_running_loop(),'call_later') as timer:
                b.receive(dict(command='on_stream_stop',stream_id=2))
                if mode=='live' or user=='unknown':
                    timer.assert_not_called()
                    continue
                _,callback,sid,ts=timer.call_args.args
                callback(sid,ts)
                callback(sid,ts)
                self.assertEqual(b.queue.get_nowait()[-3:],('admin','audio-only',''))
                self.assertTrue(b.queue.empty())
    async def test_simulation(self):
        import time
        from unittest.mock import AsyncMock
        b=self.b
        b.mode='shadow'
        b.speak=AsyncMock()
        b.cad=lambda path,data:dict(live=False,reply='Unit mismatch' if data['Claimed']=='wrong' else 'Simulation only. Arrived at Scene' if data['Code']=='10-97' else 'Simulation only. Receiving Well')
        for i,(phrase,claim) in enumerate([('Central on scene',''),('Central ten two','wrong'),('Central 10:02','')]):
            b.queue.put_nowait((1,time.time(),str(i),False,{},claim,'officer',command(phrase,.99),''))
        task=asyncio.create_task(b.radio())
        try:
            async with asyncio.timeout(2):
                while b.speak.await_count<2:await asyncio.sleep(.01)
            self.assertEqual(b.speak.await_count,2)
            b.speak.assert_any_await('officer','Central. Simulation only. Arrived at Scene. No action taken.',False)
            b.speak.assert_any_await('officer','Central. Ten four. Simulation only.',False)
            self.assertTrue(b.queue.empty())
        finally:
            task.cancel()
            await asyncio.gather(task,return_exceptions=True)
    async def test_channel_status(self):
        b=self.b
        b.mode='shadow'
        for sid,phrase,expected in [(1,'central my status','desk-status'),(2,'central on scene','10-97'),(3,'central what time is it','10-36'),(4,'central [unk]','audio-only')]:
            b.receive(dict(command='on_stream_start',channel='Test',stream_id=sid,codec='opus',**{'from':'admin'}))
            b.audio_packet(struct.pack('!BII',1,sid,1)+b'frame')
            b.receive(dict(command='on_transcription',stream_id=sid,sender='different',confidence=.70,text='unverified'))
            with patch('listen.recognize',return_value=(phrase,.76)):
                b.receive(dict(command='on_stream_stop',stream_id=sid))
                await asyncio.gather(*b.local_tasks)
            item=b.queue.get_nowait()
            self.assertEqual(item[-2],expected)
            self.assertEqual(item[3],False if sid==1 else 'check-only')
    async def test_mapped_check(self):
        b=self.b
        b.mode='shadow'
        b.receive(dict(command='on_stream_start',channel='Test',stream_id=9,codec='opus',**{'from':'admin'}))
        b.audio_packet(struct.pack('!BII',1,9,1)+b'frame')
        b.receive(dict(command='on_transcription',stream_id=9,sender='other',text='Central on scene',confidence=.99))
        with patch('listen.recognize',return_value=('central ten two',.95)):
            b.receive(dict(command='on_stream_stop',stream_id=9))
            await asyncio.gather(*b.local_tasks)
        self.assertEqual(b.queue.get_nowait()[3:],(False,{},'','admin','10-02',''))
        self.assertTrue(b.queue.empty())
    async def test_local_stream(self):
        b=self.b
        b.mode='shadow'
        start=dict(command='on_stream_start',channel='Test',stream_id=7,codec='opus',**{'from':'admin'})
        b.receive(start)
        b.audio_packet(struct.pack('!BII',1,7,1)+b'frame')
        with patch('listen.recognize',return_value=('central on scene',.99)):
            b.receive(dict(command='on_stream_stop',stream_id=7))
            await asyncio.gather(*b.local_tasks)
        row=b.queue.get_nowait()
        self.assertEqual((row[3],row[-3:]),('check-only',('admin','10-97','')))
        b.receive(dict(start,stream_id=8))
        b.audio_packet(struct.pack('!BII',1,8,1)+b'frame')
        b.audio_packet(struct.pack('!BII',1,8,3)+b'frame')
        self.assertNotIn(8,b.audio)
        b.mode='live'
        b.receive(dict(start,stream_id=9))
        self.assertIn(9,b.audio)
        for sid,phrase,expected in [(10,'central my status','desk-status'),(11,'central on scene','status-offer-10-97'),(12,'central ten two','10-02'),(13,'central officer down','unclear')]:
            b.receive(dict(start,stream_id=sid))
            b.audio_packet(struct.pack('!BII',1,sid,1)+b'frame')
            b.receive(dict(command='on_transcription',stream_id=sid,sender='other',confidence=.99,text='Central on scene'))
            with patch('listen.recognize',return_value=(phrase,.99)):
                b.receive(dict(command='on_stream_stop',stream_id=sid))
                await asyncio.gather(*b.local_tasks)
            self.assertEqual(b.queue.get_nowait()[-2],expected)

    async def test_private_audio(self):
        b=self.b
        events=[]
        class WS:
            async def send(self,item):
                if isinstance(item,str):
                    data=json.loads(item);events.append(data)
                    if data['command']=='start_stream':
                        b.receive({'seq':data['seq'],'success':True,'stream_id':101})
                else:events.append(item)
        b.ws=WS();b.online.set()
        with patch('bridge.voice',return_value=[b'frame']):
            await b.speak('officer','Central ten four')
        self.assertEqual(events[0]['for'],'officer')
        self.assertEqual(struct.unpack('<HBB',base64.b64decode(events[0]['codec_header'])),(16000,1,20))
        self.assertEqual(events[1],struct.pack('!BII',1,101,0)+b'frame')
        self.assertEqual(events[2]['command'],'stop_stream')
        with patch('bridge.voice',return_value=[b'frame']):
            await b.speak('channel','Priority one',broadcast=True)
        self.assertNotIn('for',events[3])
        self.assertNotIn('username',events[3])
        self.assertEqual(events[3]['channel'],'Test')
    @unittest.skipUnless(os.getenv('CENTRAL_AUDIO_TEST'),'Requires Linux speech runtime')
    def test_audio(self):
        from listen import recognize
        phrase,score=recognize(voice('Central, radio check.'))
        self.assertEqual(command(phrase,score),'10-02')
        frames=voice('One two Alpha one nine zero one, Central. Ten four.')
        self.assertGreater(len(frames),60)
        self.assertTrue(all(0<len(f)<1500 for f in frames))

if __name__=='__main__':unittest.main()

class TestRadioLog(unittest.IsolatedAsyncioTestCase):
    async def test_code_four(self):
        import time
        b=Bridge({'ZELLO_USERNAME':'central','ZELLO_CHANNEL':'Test'})
        b.mode='live'
        now=time.time()
        def heard(body,conflict=False):
            return b.local_status('admin',False,body,1,body,1,now,conflict)
        self.assertFalse(heard('code four'))
        b.welfare['admin',False]=now-5
        for body in ('code four','central code 4'):
            self.assertTrue(heard(body))
            self.assertEqual(b.queue.get_nowait()[7],'10-99')
        self.assertFalse(heard('not code four'))
        self.assertFalse(heard('code four',True))
        b.welfare['admin',False]=now-100
        self.assertFalse(heard('code four'))

    async def test_log_scope(self):
        from bridge import field_update
        for text in ('unit two on scene','making contact at the front door','open door on the east side making entry','subject detained','all clear securing the building','dispatch correction on that last east door not west','shots fired','i need backup'):
            self.assertTrue(field_update(text),text)
        for text in ('central run person','central my status','central ten eight','code four','code for','central check plate','confirm check'):
            self.assertFalse(field_update(text),text)
    @unittest.skipUnless(os.getenv('CENTRAL_AUDIO_TEST'),'linux opus')
    async def test_ogg(self):
        from bridge import ogg_opus
        data=ogg_opus([b'\xf8\xff\xfe']*5)
        self.assertEqual(data.count(b'OggS'),7)
        self.assertIn(b'OpusHead',data)

    async def test_picture(self):
        from bridge import dispatch_request,field_update
        for text in ('central give me the picture','central brief me'):
            self.assertEqual(dispatch_request(text,1),('desk-picture',''))
            self.assertFalse(field_update(text))
        self.assertIsNone(dispatch_request('central give me the picture',.2))

    async def test_priority_one_holds_only_routine_copy(self):
        from unittest.mock import AsyncMock,Mock
        import time
        b=Bridge({'ZELLO_USERNAME':'central','ZELLO_CHANNEL':'Test'})
        b.mode='live'
        b.assignments={'officer':'A'}
        b.speak=AsyncMock()
        for hold in (True,False):
            ts=time.time()
            b.streams[5]=('officer',ts,False)
            b.captures[5,ts]='A'
            b.cad=Mock(return_value={'logged':True,'holdCopy':hold,'reply':'Copy'})
            with patch('bridge.ogg_opus',return_value=b'OggS'):
                self.assertTrue(await b.capture_update(5,ts,b.streams[5],'walking around the building',1,[]))
            b.cad.assert_called_once()
            if hold:b.speak.assert_not_awaited()
            else:b.speak.assert_awaited_once_with('officer','Copy')
