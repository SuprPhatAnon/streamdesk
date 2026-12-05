'use strict';
// Shared visual rules for the live garden and its isolated playground.
const gardenCommon=Object.freeze({
 types:Object.freeze(['strawberry','tomato','carrot','eggplant','pumpkin','cucumber']),
 commands:Object.freeze(['!dance','!leave','!rejoin','!change <type>','!hug <name>','!together [name]','!jail [name]','!adjail']),
 botSize:32,
 botImage:'/static/garden-lab-assets/phatbotslim-robot-v1.png',
 jailMilliseconds:300000,
 jailMessage:'{user} was sent to garden jail for 5 minutes!',
 jailExtendedMessage:'{user}’s sentence was extended by 5 minutes! Time left: {remaining}.',
 remaining(until,now){const seconds=Math.max(0,Math.ceil((until-now)/1000));return `${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,'0')}`},
 bounds(total,size,jailed){const start=jailed?total*.70+6:0,width=Math.max(1,jailed?total*.30-6:total*.70-6),footprint=Math.max(size*2,140),scale=Math.min(1,width/footprint),padding=Math.max(0,(footprint-size)*scale/2),min=start+padding;return {scale,min,max:Math.max(min,start+width-size*scale-padding)}}
});
