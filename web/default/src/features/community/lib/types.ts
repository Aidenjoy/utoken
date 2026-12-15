// All snowflake identifiers stay strings on both sides of the API.
export type Policy = {
  Enabled: boolean
  Publishing: boolean
  Comments: boolean
  Interactions: boolean
  Templates: boolean
  Contests: boolean
  Boards: boolean
  Popular: boolean
  Week: boolean
  Month: boolean
  Leaders: boolean
  Rewards: boolean
  Notifications: boolean
  Recommendations: boolean
  Review: 'pre' | 'post'
  Exempt?: number[]
  PublishLimit: number
  CommentLimit: number
  Categories: string[]
  Tags: string[]
}
export type Creator = {
  UserID: number
  Nickname: string
  Bio: string
  Avatar: string
  Honor: string
  Followers: number
  Following: number
  Likes: number
  Followed: boolean
  Blocked: boolean
  Restricted: boolean
}
export type Settings = {
  Revision: number
  Policy: Policy
  Me: Creator
  Restricted: boolean
}
export type Source = {
  SourceID: string
  Source: 'image' | 'video' | 'order'
  Index: number
  Origin: string
  Model: string
  Kind: 'image' | 'video'
  Created: number
}

export type Work = {
  ID: string
  UserID: number
  Revision: number
  Title: string
  Description: string
  Model: string
  Origin: string
  Kind: 'image' | 'video'
  Category: string
  Tags: string[]
  Prompt: string
  TemplateID: string
  HasTemplate?: boolean
  Status: string
  Quality: boolean
  Featured: boolean
  Recommended: boolean
  Reviewed: boolean
  Likes: number
  Comments: number
  Saves: number
  Liked: boolean
  Saved: boolean
  Created: number
  Reason: string
  Author: Creator
}

export type Comment = {
  ID: string
  Revision: number
  UserID: number
  WorkID: string
  ParentID: string
  Author: Creator
  Body: string
  Reason: string
  Reviewed: boolean
  Status: string
  Created: number
}

export type Subject = 'work' | 'comment' | 'user'
export type Ticket = {
  ID: string
  Target: Subject
  TargetID: string
  UserID: number
  Kind: 'report' | 'appeal'
  Body: string
  Status: 'pending' | 'resolved' | 'dismissed'
  Reason: string
  Created: number
}
export type Page<T> = { Rows: T[]; Total: number }
export type Template = {
  ID: string
  Title: string
  Status: string
  MemberOnly: boolean
  Uses: number
}
export type Query = {
  work?: string
  creator?: number
  publish?: number
  contest?: string
  view?: 'mine' | 'blocks' | 'saved' | 'cases' | 'comments' | 'leaders'
}
export type Stats = {
  Works: number
  Creators: number
  Templates: number
  Uses: number
  Participants: number
  Reviewed: number
  Approved: number
  Points: string
  Converted: number
}
export type AdminProps = { tab: string; role: number; uid: number }
