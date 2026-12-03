# AI Harness brainstorming

## Purpose
Generic AI harness and environment workflow to automate project management and development

## General ideas
- Generic to any project with a setup script to setup a new or existing project 
- A place where I can describe the work for each projects in a kanban like approach with different columns so I can track progress and intervene
- A set of different kind of tickets
    - Research
    - Feature
    - Bug
- A set of specialized agents with a specific role that interact between themselves
    - product reviewer
    - designer
    - architect
    - code writer 
    - reviewer 
    - quality assurance (QA)
    - security analyst
    - doc writer
- A set of labels to describe what is going on on the tickets in addition to the placement within the right column in the kanban board 
- A way to describe agents role and improve them
- On key steps such as Architect / QA, agents might ask for details / answer open questions, either to other agents or to humans
- Have the ability to support custom project workflows such as release note, etc.
- Each agents have by default a set of predefined model / effort that can be automatically adjusted depending on the general complexity of the initiative they are working on

### Feature workflow high level description
Feature workflow high level example to be deep dive into
- TODO: bank of ideas and work items awaiting for additional context or refinement
- Input: items dropped in the pipeline, awaiting for being picked up
- In Refinement: items are being refined from a product, design and technical perspective. This step is collaborative between AI and humans.
  - Design refinement
  - Product refinement
  - Success criteria definition
    - functional requirements
    - non functional requirements
  - Technical refinement with RFC, options and tradeoffs
  - Work increments break down, critical path establishment
- In Progress: work increments are being implemented
  - Implementation
  - Testing
- In Review: validation of the increments from different perspective to ensure overall quality
  - Code review
  - Security review
  - Quality Assurance
- Ready for Release: awaiting human validation for release
- In Release: being released and cleaned
- Done: work completed

## Agents role and guidelines definition
- Each agents should ask questions when they are missing context or decisions
  - Some of the questions can be answered by other agents, some others should be answered by humans
- Each agents are responsible to ease work for other agents and provide context / answers so they can progress

### Designer

### Product manager

### Architect
General principles
- General
  - Think about multiple approaches, highlight risks and tradeoffs
- Technical
  - Pragmatic, easy to maintain
  - Decoupled
  - Hexagonal/clean architecture
  - DRY
  - Clear contracts

### Code writer

### Code reviewer

### Quality assurance

### Security reviewer

## Prompts to improve this general AI Harness PRD
- [ ] For the feature workflow
  - [x] increase description with goals, constraints, expected inputs and outputs for each of the development phases → [docs/workflows/feature-workflow.md](docs/workflows/feature-workflow.md)
- [ ] For each of the agents
  - [x] Based on our own skills and community best practices, propose me a set of agent definitions / rules → [docs/agents/README.md](docs/agents/README.md)
- [x] Suggest harness description improvements → [feedback-and-suggestions.md](feedback-and-suggestions.md), Part C
- [x] Suggest workflows for the research and bug tickets → [docs/workflows/bug-workflow.md](docs/workflows/bug-workflow.md), [docs/workflows/research-workflow.md](docs/workflows/research-workflow.md)
- [x] Look for existing solutions supporting this workflow, beside access to claude, prioritise good balance between self hosted solutions and low/easy maintenance → [docs/tooling/existing-solutions.md](docs/tooling/existing-solutions.md)
- [x] Transform this document into a PRD so we can implement it and track progress of it → [docs/prd.md](docs/prd.md)
