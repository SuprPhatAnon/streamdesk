'use strict';
(()=>{
 const $=id=>document.getElementById(id);let state=null,target=0,sequence=0;
 const status=text=>$('status').textContent=text;
 function finish(){if(!state||state.finished)return;state.finished=true;state.target=target;state.winner=[...state.guesses].sort((a,b)=>Math.abs(a.value-target)-Math.abs(b.value-target)||a.order-b.order)[0];numberGame.update(state);status('Local game finished.');}
 $('start').onsubmit=e=>{e.preventDefault();if(state&&!state.finished){status('Reset the running game first.');return}const limit=Number($('limit').value);if(!Number.isInteger(limit)||limit<2||limit>1000000000)return;target=Math.floor(Math.random()*limit);sequence=0;state={visible:true,finished:false,limit,endsAt:new Date(Date.now()+180000).toISOString(),guesses:[]};$('value').max=limit-1;numberGame.update(state);status(`Local game started: 0–${limit-1}.`)};
 $('guess').onsubmit=e=>{e.preventDefault();if(!state||state.finished){status('Start a game first.');return}if(Date.now()>=Date.parse(state.endsAt)){finish();return}const name=$('name').value.trim(),id=name.toLowerCase(),value=Number($('value').value);if(!name||!Number.isInteger(value)||value<0||value>=state.limit){status('Choose a whole number in range.');return}const old=state.guesses.find(g=>g.id===id);if(old?.value!==value){state.guesses=state.guesses.filter(g=>g.id!==id);state.guesses.push({id,name,value,order:++sequence});numberGame.update(state)}status(`${name} guessed ${value}.`)};
 $('finish').onclick=finish;$('reset').onclick=()=>{state=null;numberGame.update(null);status('Local game hidden.')};setInterval(()=>{if(state&&!state.finished&&Date.now()>=Date.parse(state.endsAt))finish()},250);
})();
