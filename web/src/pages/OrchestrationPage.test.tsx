import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { OrchestrationPage } from "./OrchestrationPage";

afterEach(()=>{cleanup();vi.restoreAllMocks()});
const project={id:"project-1",name:"Acme External",description:"",kind:"pentest",blackboard_protocol:"fgs",scope:{},defaults:{},created_at:"",updated_at:""};
const gate={id:"gate-1",project_id:"project-1",task_id:"runtime-task-1",asset_id:"asset-1",action:"test",reason:"first test",status:"pending",requested_by_kind:"runtime",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z",asset_value:"example.com",asset_type:"root_domain",scope_status:"in_scope"};
const gateAttention={id:"attention-1",project_id:"project-1",kind:"gate_decision",source_id:"gate-1",title:"Asset gate: test",summary:"first test",status:"open",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z",gate};
const message={id:"message-1",project_id:"project-1",task_id:"runtime-task-1",type:"question",subject:"May I probe?",body:"Need a decision",sender_kind:"runtime",sender_actor_id:"runtime",recipient_kind:"operator",status:"unread",created_at:"2026-01-01T00:00:00Z"};
const messageAttention={id:"attention-2",project_id:"project-1",kind:"message_reply",source_id:"message-1",title:"May I probe?",summary:"Need a decision",status:"open",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z",message};
function renderPage(){return render(<MemoryRouter initialEntries={["/projects/project-1/orchestration"]}><Routes><Route path="/projects/:projectId/orchestration" element={<OrchestrationPage/>}/></Routes></MemoryRouter>)}
function mockFetch(items:unknown[]){return vi.fn(async(input:RequestInfo|URL)=>{const url=String(input);const json=(body:unknown,status=200)=>new Response(JSON.stringify(body),{status,headers:{"Content-Type":"application/json"}});
 if(url.includes("/orchestration/attention"))return json({items});
 if(url.includes("/dashboard"))return json({counts:{}});
 if(url.endsWith("/api/projects/project-1"))return json(project);
 return json({error:"not found"},404)})}
describe("OrchestrationPage",()=>{
 it("shows a pending Asset Gate in Needs you and approves it",async()=>{const user=userEvent.setup();let decided=false;vi.stubGlobal("fetch",vi.fn(async(input:RequestInfo|URL,init?:RequestInit)=>{if(init?.method==="POST"&&String(input).includes("/decision")){decided=true;return new Response(JSON.stringify({...gate,status:"approved"}),{status:200,headers:{"Content-Type":"application/json"}})}return mockFetch(decided?[]:[gateAttention])(input)}));
  renderPage();expect(await screen.findByText("Asset gate: test")).toBeInTheDocument();expect(screen.getByText(/example\.com/)).toBeInTheDocument();expect(screen.getByText(/Task runtime-/)).toBeInTheDocument();
  await user.click(screen.getByRole("button",{name:"Approve"}));expect(await screen.findByText("Gate approved")).toBeInTheDocument();expect(decided).toBe(true);expect(screen.getByText("Nothing needs you")).toBeInTheDocument()});
 it("replies to an unanswered operator question",async()=>{const user=userEvent.setup();const posts:unknown[]=[];let answered=false;vi.stubGlobal("fetch",vi.fn(async(input:RequestInfo|URL,init?:RequestInit)=>{const url=String(input);if(init?.method==="POST"&&url.includes("/reply")){answered=true;posts.push(JSON.parse(String(init.body)));return new Response(JSON.stringify(message),{status:201,headers:{"Content-Type":"application/json"}})}return mockFetch(answered?[]:[messageAttention])(input)}));
  renderPage();expect((await screen.findAllByText("May I probe?")).length).toBeGreaterThan(0);await user.type(screen.getByLabelText("Reply to May I probe?"),"Yes, inside Scope");await user.click(screen.getByRole("button",{name:"Send reply"}));expect(await screen.findByText("Reply sent")).toBeInTheDocument();expect(posts).toEqual([{body:"Yes, inside Scope"}]);expect(screen.getByText("Nothing needs you")).toBeInTheDocument()});
});
